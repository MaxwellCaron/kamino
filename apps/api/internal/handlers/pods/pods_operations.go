package pods

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/inventoryops"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type podOperationKey struct{}

func podOperationID(ctx context.Context) uuid.UUID {
	id, _ := ctx.Value(podOperationKey{}).(uuid.UUID)
	return id
}

func checkpointError(err error) *httpx.RequestError {
	return &httpx.RequestError{Status: http.StatusInternalServerError, UserMessage: "Could not record pod operation progress", Operation: "checkpoint pod operation", Err: err}
}

func (h *PodsHandler) beginPodOperation(ctx context.Context, kind, scope string, folder *uuid.UUID) (context.Context, *httpx.RequestError) {
	return beginPodOperation(ctx, database.New(h.DB), kind, scope, folder)
}

func beginPodOperation(ctx context.Context, q *database.Queries, kind, scope string, folder *uuid.UUID) (context.Context, *httpx.RequestError) {
	id, err := q.BeginPodOperation(ctx, database.BeginPodOperationParams{Kind: kind, Scope: scope, FolderID: folder})
	if errors.Is(err, pgx.ErrNoRows) {
		return ctx, &httpx.RequestError{Status: http.StatusConflict, UserMessage: "A pod operation is in progress or awaiting administrator review"}
	}
	if err != nil {
		return ctx, checkpointError(err)
	}
	return context.WithValue(ctx, podOperationKey{}, id), nil
}

// Record the external path before submission so an interrupted provider call can be reviewed
// even if the pool was created before Kamino recorded its folder reference.
func (h *PodsHandler) createOperationPool(ctx context.Context, parentID uuid.UUID, name string) (uuid.UUID, *httpx.RequestError) {
	parent, err := h.Service.Resources.Resolve(ctx, parentID)
	if err != nil {
		return uuid.Nil, inventoryRequestError(err)
	}
	path, err := proxmoxinventory.PoolPath(parent, name)
	if err != nil {
		return uuid.Nil, inventoryRequestError(err)
	}
	q := database.New(h.DB)
	op := podOperationID(ctx)
	if _, err := q.RecordPodPoolIntent(ctx, database.RecordPodPoolIntentParams{ID: op, TargetPool: path}); err != nil {
		return uuid.Nil, checkpointError(err)
	}
	id, err := h.Service.CreateFolder(ctx, parentID, name)
	if err != nil {
		return uuid.Nil, inventoryRequestError(err)
	}
	if err := q.SetPodOperationFolder(ctx, database.SetPodOperationFolderParams{ID: op, FolderID: &id}); err != nil {
		return uuid.Nil, checkpointError(err)
	}
	return id, nil
}

// Successful commands clear the journal at their commit point. Any row left by an
// error or process exit fences retries until the administrator reconciles its effects.
func (h *PodsHandler) reviewUnfinishedPodOperation(ctx context.Context) {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := database.New(h.DB).MarkPodOperationForReview(writeCtx, podOperationID(ctx)); err != nil {
		log.Printf("mark pod operation %s for review: %v", podOperationID(ctx), err)
	}
}

func (h *PodsHandler) completePodOperation(ctx context.Context) *httpx.RequestError {
	if err := database.New(h.DB).EndPodOperation(ctx, podOperationID(ctx)); err != nil {
		return checkpointError(err)
	}
	return nil
}

type podOperationReview struct {
	database.PodOperations
	VMs []database.PodOperationVms `json:"vms"`
}

// A successful clone task establishes that a clone was created, but only the
// expected UUID establishes that the VM currently occupying its VMID belongs to it.
func (h *PodsHandler) observeOperationVM(ctx context.Context, vm database.PodOperationVms, guests func() (map[int]proxmox.VM, error)) string {
	task := "Task outcome unconfirmed"
	if vm.TaskUpid != "" {
		if s, err := h.PX.GetTaskStatus(ctx, vm.TaskNode, vm.TaskUpid); err == nil {
			task = vm.TaskKind + " task " + s.Status
			if s.ExitStatus != "" {
				task += " (" + s.ExitStatus + ")"
			}
		}
	}
	visible, err := guests()
	if err != nil {
		return task + ", VM location unconfirmed"
	}
	live, ok := visible[int(vm.Vmid)]
	if !ok {
		if present, err := h.PX.ClusterHasVMID(ctx, int(vm.Vmid)); err == nil && !present {
			return task + ", VM absent from cluster"
		}
		return task + ", VM location unconfirmed"
	}
	if live.Type != vm.GuestType {
		return task + ", VM identity differs"
	}
	_, err = proxmox.VerifyVMIdentity(ctx, h.PX, proxmox.GuestType(vm.GuestType), live.Node, int(vm.Vmid), vm.ExpectedUuid)
	switch {
	case err == nil:
		return task + ", expected VM present on " + live.Node
	case errors.Is(err, proxmox.ErrVMIdentityMismatch):
		return task + ", VM identity differs"
	default:
		return task + ", VM identity unconfirmed"
	}
}

func (h *PodsHandler) loadPodReviews(ctx context.Context) ([]podOperationReview, error) {
	q := database.New(h.DB)
	rows, err := q.ListPodOperationsForReview(ctx)
	if err != nil {
		return nil, err
	}
	guests := sync.OnceValues(func() (map[int]proxmox.VM, error) {
		list, err := h.PX.GetVMs(ctx)
		if err != nil {
			return nil, err
		}
		byID := make(map[int]proxmox.VM, len(list))
		for _, guest := range list {
			byID[guest.VMID] = guest
		}
		return byID, nil
	})
	reviews := make([]podOperationReview, 0, len(rows))
	for _, row := range rows {
		vms, err := q.ListPodOperationVMs(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		if vms == nil {
			vms = []database.PodOperationVms{}
		}
		for i, vm := range vms {
			vms[i].Observation = h.observeOperationVM(ctx, vm, guests)
			if err := q.ObservePodOperationVM(ctx, database.ObservePodOperationVMParams{OperationID: row.ID, Vmid: vm.Vmid, Observation: vms[i].Observation}); err != nil {
				return nil, err
			}
		}
		reviews = append(reviews, podOperationReview{PodOperations: row, VMs: vms})
	}
	return reviews, nil
}

func (h *PodsHandler) RecoverPodOperations(ctx context.Context) error {
	if err := database.New(h.DB).MarkInterruptedPodOperations(ctx); err != nil {
		return err
	}
	reviews, err := h.loadPodReviews(ctx)
	if err == nil && len(reviews) > 0 {
		log.Printf("%d unfinished pod operations require review", len(reviews))
	}
	return err
}

func (h *PodsHandler) ListPodOperationReviews(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}
	if !httpx.RequireManagementPermission(c, h.Authz, principalID, authorization.ManagementPermissionAdministrator) {
		return
	}
	rows, err := h.loadPodReviews(c.Request.Context())
	if err != nil {
		httpx.WriteRequestError(c, checkpointError(err))
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (h *PodsHandler) ResolvePodOperationReview(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}
	if !httpx.RequireManagementPermission(c, h.Authz, principalID, authorization.ManagementPermissionAdministrator) {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.WriteInvalidRequest(c, "invalid operation ID")
		return
	}
	q := database.New(h.DB)
	members, err := q.ListPodOperationVMs(c.Request.Context(), id)
	if err != nil {
		httpx.WriteRequestError(c, checkpointError(err))
		return
	}
	for _, vm := range members {
		if vm.TaskUpid != "" {
			status, err := h.PX.GetTaskStatus(c.Request.Context(), vm.TaskNode, vm.TaskUpid)
			if err == nil && status.Status == "running" {
				httpx.WriteConflict(c, "An upstream task is still running")
				return
			}
		}
	}
	n, err := q.CompletePodOperationReview(c.Request.Context(), id)
	if err != nil {
		httpx.WriteRequestError(c, checkpointError(err))
		return
	}
	if n == 0 {
		httpx.WriteConflict(c, "Operation is no longer awaiting review")
		return
	}
	h.Audit.RecordSuccess(c.Request.Context(), audit.EventParams{ActorPrincipalID: &principalID, TargetKind: "pod", ActionKind: "pod.operation.review", Metadata: map[string]any{"operation_id": id, "reviewed_vms": members}})
	c.Status(http.StatusNoContent)
}

func cloneScope(pod, owner uuid.UUID) string { return fmt.Sprintf("clone/%s/%s", pod, owner) }

func (h *PodsHandler) deletePodVMByInventory(ctx context.Context, itemID uuid.UUID, name string) error {
	q := database.New(h.DB)
	vm, err := q.GetProxmoxVMByInventoryItemID(ctx, itemID)
	if err != nil {
		return err
	}
	snapshot, err := h.Service.Resources.Current(ctx)
	if err != nil {
		return err
	}
	item, err := snapshot.Item(itemID)
	if errors.Is(err, pgx.ErrNoRows) {
		exists, err := h.PX.ClusterHasVMID(ctx, int(vm.Vmid))
		if err != nil {
			return err
		}
		if !exists {
			return nil
		}
		return fmt.Errorf("VM %d exists outside the visible pod inventory", vm.Vmid)
	}
	if err != nil {
		return err
	}
	if item.Vmid == nil || *item.Vmid != vm.Vmid || item.PoolID != vm.PoolPath || *item.GuestType != vm.GuestType || proxmox.IsVMIDOnlyIdentity(int(vm.Vmid), vm.UpstreamUuid) {
		return fmt.Errorf("VM %d placement or identity needs review before deletion", vm.Vmid)
	}
	if _, err := proxmox.VerifyVMIdentity(ctx, h.PX, proxmox.GuestType(*item.GuestType), *item.Node, int(vm.Vmid), vm.UpstreamUuid); err != nil {
		return err
	}
	// Compensating a just-created template uses its existing clone checkpoint.
	if err := q.RecordPodOperationVM(ctx, database.RecordPodOperationVMParams{
		OperationID: podOperationID(ctx), ExpectedUuid: vm.UpstreamUuid, SourceItemID: itemID,
		Action: "delete", GuestType: *item.GuestType, Node: *item.Node, Vmid: vm.Vmid, Name: name,
	}); err != nil {
		return err
	}
	ctx = h.withPodVMTask(ctx, vm.Vmid, "Delete VM")
	return h.deleteClonedPodProxmoxVM(ctx, *item.Node, int(vm.Vmid))
}

func (h *PodsHandler) beginCatalogClone(ctx context.Context, pod publishedPodBase, owner uuid.UUID) (context.Context, *httpx.RequestError) {
	tx, err := h.DB.Begin(ctx)
	if err != nil {
		return ctx, checkpointError(err)
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	row, err := q.GetPublishedPodForDelete(ctx, pod.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ctx, &httpx.RequestError{Status: http.StatusConflict, UserMessage: "Publication no longer exists"}
	}
	if err != nil {
		return ctx, checkpointError(err)
	}
	busy, err := q.PodOperationScopeBusy(ctx, "publish/"+row.SourceFolderID.String())
	if err != nil {
		return ctx, checkpointError(err)
	}
	if busy {
		return ctx, &httpx.RequestError{Status: http.StatusConflict, UserMessage: "Publication has an unfinished operation"}
	}
	next, e := beginPodOperation(ctx, q, "Clone published pod", cloneScope(pod.ID, owner), nil)
	if e != nil {
		return ctx, e
	}
	if err := tx.Commit(ctx); err != nil {
		return ctx, checkpointError(err)
	}
	return next, nil
}

func (h *PodsHandler) recordDeletionPlan(ctx context.Context, q *database.Queries, plan inventory.FolderDeletionPlan) error {
	for _, vm := range plan.ProxmoxVMs {
		if err := q.RecordPodOperationVM(ctx, database.RecordPodOperationVMParams{
			OperationID: podOperationID(ctx), ExpectedUuid: vm.UpstreamUUID, SourceItemID: vm.InventoryItemID, Action: "delete", GuestType: vm.GuestType, Node: vm.Node, Vmid: vm.VMID, Name: vm.Name,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (h *PodsHandler) deleteJournaledFolderVM(ctx context.Context, vm inventory.FolderDeletionVM) error {
	ctx = h.withPodVMTask(ctx, vm.VMID, "Delete VM")
	return inventoryops.ProxmoxFolderResourceDeleteVM(h.PX)(ctx, vm)
}

func (h *PodsHandler) withPodVMTask(ctx context.Context, vmid int32, kind string) context.Context {
	id := podOperationID(ctx)
	if id == uuid.Nil {
		return ctx
	}
	return proxmox.WithTaskObserver(ctx, func(ctx context.Context, task proxmox.Task) error {
		return database.New(h.DB).RecordPodOperationTask(ctx, database.RecordPodOperationTaskParams{
			OperationID: id, Vmid: vmid, TaskNode: task.Node, TaskUpid: task.UPID, TaskKind: kind,
		})
	})
}
