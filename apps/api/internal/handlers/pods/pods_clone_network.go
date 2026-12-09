package pods

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/vmactions"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

func segmentAssignmentsFromPublishedCloneResults(results []clonePublishedVMResult) map[string]string {
	assignments := make(map[string]string, len(results))
	for _, result := range results {
		if result.router {
			continue
		}
		if result.published.SegmentKey != nil {
			assignments[result.published.Name] = *result.published.SegmentKey
		}
	}
	return assignments
}

func (h *PodsHandler) clonedPodNetworkMetadata(
	ctx context.Context,
	clone database.ClonedPods,
) (clonedPodNetworkResponse, error) {
	target, reqErr := h.resolvePodCloneTarget(ctx, clone.CloneTargetKey)
	if reqErr != nil {
		return clonedPodNetworkResponse{}, reqErr
	}
	return h.buildPodNetworkMetadata(target, clone.NetworkProfileKey, clone.NetworkNumber)
}

func (h *PodsHandler) waitForPodVMTargetsVisible(
	ctx context.Context,
	targets []podNetworkVMTarget,
) *httpx.RequestError {
	wanted := make(map[int]struct{}, len(targets))
	for _, target := range targets {
		wanted[target.clone.VMID] = struct{}{}
	}

	check := func() (bool, error) {
		vms, err := h.PX.GetVMs(ctx)
		if err != nil {
			return false, err
		}
		found := make(map[int]struct{}, len(wanted))
		for _, vm := range vms {
			if _, ok := wanted[vm.VMID]; ok {
				found[vm.VMID] = struct{}{}
			}
		}
		return len(found) == len(wanted), nil
	}

	deadline := time.After(30 * time.Second)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		ready, err := check()
		if err != nil {
			return &httpx.RequestError{
				Status:      http.StatusBadGateway,
				UserMessage: "failed to detect cloned VMs",
				Operation:   "detect cloned VMs in Proxmox",
				Err:         err,
			}
		}
		if ready {
			return nil
		}

		select {
		case <-ctx.Done():
			return &httpx.RequestError{
				Status:      http.StatusBadGateway,
				UserMessage: "clone canceled while waiting for VMs",
				Operation:   "wait for cloned VMs",
				Err:         ctx.Err(),
			}
		case <-deadline:
			return &httpx.RequestError{
				Status:      http.StatusConflict,
				UserMessage: "cloned VMs were not detected in Proxmox",
			}
		case <-ticker.C:
		}
	}
}

func (h *PodsHandler) waitForPodVMTargetsReady(
	ctx context.Context,
	targets []podNetworkVMTarget,
) *httpx.RequestError {
	if reqErr := h.waitForPodVMTargetsVisible(ctx, targets); reqErr != nil {
		return reqErr
	}

	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(h.vmOperationConcurrencyLimit())
	for _, target := range targets {
		group.Go(func() error {
			if err := h.PX.WaitForVMConfigUnlocked(gctx, target.clone.TargetNode, target.clone.VMID, h.RouterCloneConfig.RouterWaitTimeout); err != nil {
				return fmt.Errorf("wait for VM %d config unlock: %w", target.clone.VMID, err)
			}
			if err := h.PX.WaitForVMStorageReady(gctx, target.clone.TargetNode, target.clone.VMID, h.RouterCloneConfig.RouterWaitTimeout); err != nil {
				return fmt.Errorf("wait for VM %d storage readiness: %w", target.clone.VMID, err)
			}
			return nil
		})
	}

	if err := group.Wait(); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "cloned virtual machines were not ready",
			Operation:   "wait for cloned pod VM readiness",
			Err:         err,
		}
	}

	return nil
}

func (h *PodsHandler) waitForClonedVMsReady(
	ctx context.Context,
	results []clonePublishedVMResult,
) *httpx.RequestError {
	return h.waitForPodVMTargetsReady(ctx, podNetworkTargetsFromCloneResults(results))
}

func (h *PodsHandler) configureClonedPodNetwork(
	ctx context.Context,
	clone database.ClonedPods,
	results []clonePublishedVMResult,
) *httpx.RequestError {
	cloneTarget, reqErr := h.resolvePodCloneTarget(ctx, clone.CloneTargetKey)
	if reqErr != nil {
		return reqErr
	}
	if reqErr := h.ensureProfileVNetsExist(ctx, cloneTarget, clone.NetworkProfileKey); reqErr != nil {
		return reqErr
	}

	segmentByTarget := segmentAssignmentsFromPublishedCloneResults(results)
	return h.configureProfileNetworkAttachments(
		ctx,
		cloneTarget,
		clone.NetworkProfileKey,
		clone.NetworkNumber,
		podNetworkTargetsFromCloneResults(results),
		segmentByTarget,
	)
}

func (h *PodsHandler) configurePodRouterCloudInit(
	ctx context.Context,
	cloudInitConfig *clonedRouterCloudInitConfig,
	targets []podNetworkVMTarget,
) *httpx.RequestError {
	router, reqErr := findPodNetworkRouterTarget(targets)
	if reqErr != nil {
		return reqErr
	}

	status, err := h.PX.GetVMRuntimeStatus(ctx, proxmox.GuestQEMU, router.clone.TargetNode, router.clone.VMID)
	if err != nil {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "failed to detect router status",
			Operation:   "detect cloned router runtime status",
			Err:         err,
		}
	}
	if status == "running" {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "router must be stopped before cloud-init configuration",
			Operation:   "verify cloned router stopped",
			Err:         fmt.Errorf("cloned router VM %d is already running", router.clone.VMID),
		}
	}
	if status != "stopped" {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "router must be stopped before cloud-init configuration",
			Operation:   "verify cloned router stopped",
			Err:         fmt.Errorf("cloned router VM %d is in %q state", router.clone.VMID, status),
		}
	}

	if err := h.PX.EnsureVMCloudInitDrive(ctx, router.clone.TargetNode, router.clone.VMID); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "router template is missing a cloud-init drive",
			Operation:   "verify cloned router cloud-init drive",
			Err:         err,
		}
	}
	if err := h.PX.SetVMCloudInitCustom(
		ctx,
		router.clone.TargetNode,
		router.clone.VMID,
		cloudInitConfig.Storage,
		cloudInitConfig.UserFile,
		cloudInitConfig.NetworkFile,
	); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "failed to configure router cloud-init snippets",
			Operation:   "set cloned router cloud-init custom config",
			Err:         err,
		}
	}

	if h.Actions == nil {
		return &httpx.RequestError{
			Status:      http.StatusServiceUnavailable,
			UserMessage: "failed to start router",
			Operation:   "start cloned router",
			Err:         errors.New("vm actions are unavailable"),
		}
	}
	ctx = h.withPodVMTask(ctx, int32(router.clone.VMID), "Start router")
	if err := h.Actions.PowerAction(ctx, vmactions.Target{
		ItemID:    router.clone.InventoryItemID,
		Node:      router.clone.TargetNode,
		VMID:      router.clone.VMID,
		GuestType: proxmox.GuestQEMU,
	}, vmactions.PowerActionStart); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "failed to start router",
			Operation:   "start cloned router",
			Err:         err,
		}
	}
	if err := h.PX.WaitForVMRuntimeStatus(
		ctx,
		proxmox.GuestQEMU,
		router.clone.TargetNode,
		router.clone.VMID,
		"running",
		h.RouterCloneConfig.RouterWaitTimeout,
	); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "router did not reach running state",
			Operation:   "wait for cloned router runtime running",
			Err:         err,
		}
	}

	if h.Notifier != nil {
		if err := h.Notifier.RefreshNow(ctx); err != nil {
			log.Printf("clone router: status refresh after router start failed: %v", err)
		}
	}

	return nil
}

func (h *PodsHandler) configureClonedRouter(
	ctx context.Context,
	clone database.ClonedPods,
	results []clonePublishedVMResult,
) *httpx.RequestError {
	cloneTarget, reqErr := h.resolvePodCloneTarget(ctx, clone.CloneTargetKey)
	if reqErr != nil {
		return reqErr
	}

	cloudInitConfig, err := buildRouterCloudInitConfigForProfile(clone.NetworkNumber, clone.NetworkProfileKey, cloneTarget)
	if err != nil {
		return &httpx.RequestError{
			Status:      http.StatusInternalServerError,
			UserMessage: "failed to build router cloud-init configuration",
			Operation:   "build cloned router cloud-init configuration",
			Err:         err,
		}
	}

	return h.configurePodRouterCloudInit(ctx, cloudInitConfig, podNetworkTargetsFromCloneResults(results))
}

func (h *PodsHandler) recordReclonedPodVMs(
	ctx context.Context,
	cloneID uuid.UUID,
	results []clonePublishedVMResult,
) *httpx.RequestError {
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		return &httpx.RequestError{
			Status:      http.StatusInternalServerError,
			UserMessage: "failed to record cloned pod VMs",
			Operation:   "begin recloned pod tx",
			Err:         err,
		}
	}
	defer tx.Rollback(ctx)

	q := database.New(tx)
	if err := q.DeleteClonedPodVMs(ctx, cloneID); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusInternalServerError,
			UserMessage: "failed to replace cloned pod VMs",
			Operation:   "delete cloned pod VM records",
			Err:         err,
		}
	}

	for _, result := range results {
		if err := q.InsertClonedPodVM(ctx, database.InsertClonedPodVMParams{
			ClonedPodID:      cloneID,
			PublishedPodVmID: result.published.ID,
			InventoryItemID:  result.clone.InventoryItemID,
			HostOctet:        result.published.HostOctet,
			SortOrder:        result.published.SortOrder,
		}); err != nil {
			return &httpx.RequestError{
				Status:      http.StatusInternalServerError,
				UserMessage: "failed to record cloned pod VMs",
				Operation:   "insert recloned pod VM",
				Err:         err,
			}
		}
	}

	if err := q.EndPodOperation(ctx, podOperationID(ctx)); err != nil {
		return checkpointError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusInternalServerError,
			UserMessage: "failed to record cloned pod VMs",
			Operation:   "commit recloned pod tx",
			Err:         err,
		}
	}

	return nil
}
