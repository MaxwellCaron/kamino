package pods

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/handlers/vmaccess"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/vmactions"
	"github.com/MaxwellCaron/kamino/internal/vmidalloc"
	"github.com/google/uuid"
)

type clonedVM struct {
	ExpectedUUID    uuid.UUID
	SourceItemID    uuid.UUID
	InventoryItemID uuid.UUID
	TargetNode      string
	VMID            int
	CloneTask       proxmox.CloneTask
}

// cloneVMOptions holds concurrency/cleanup hooks; exactly one of batch or requestedVMID must be set.
type cloneVMOptions struct {
	expectedUUID  uuid.UUID
	batch         *vmidalloc.Batch
	requestedVMID *int
	onStarted     func(clonedVM)
	onSynced      func(clonedVM)
}

const cloneTaskVMIDConflictRetryLimit = 3

func publishedPodTemplateIDs(vms []normalizedPublishPodVM) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(vms))
	for _, vm := range vms {
		if vm.SourceInventoryItemID != uuid.Nil {
			ids = append(ids, vm.SourceInventoryItemID)
		}
	}
	return ids
}

func newPublishedPodTemplateIDs(
	vms []normalizedPublishPodVM,
	existingVMs []database.ListPublishedPodVMsByPodIDsRow,
) []uuid.UUID {
	existing := make(map[uuid.UUID]struct{}, len(existingVMs))
	for _, vm := range existingVMs {
		existing[vm.SourceInventoryItemID] = struct{}{}
	}

	ids := make([]uuid.UUID, 0, len(vms))
	for _, vm := range vms {
		if vm.SourceInventoryItemID == uuid.Nil {
			continue
		}
		if _, ok := existing[vm.SourceInventoryItemID]; ok {
			continue
		}
		ids = append(ids, vm.SourceInventoryItemID)
	}
	return ids
}

// cloneVMIntoFolder authorizes the source, clones it into the folder, stamps a
// fresh identity, syncs pool membership, and imports it into the inventory.
func (h *PodsHandler) cloneVMIntoFolder(
	ctx context.Context,
	principalID uuid.UUID,
	sourceItemID uuid.UUID,
	placement inventory.FolderPlacement,
	targetNode string,
	name string,
	full bool,
	opts cloneVMOptions,
) (clonedVM, *httpx.RequestError) {
	source, reqErr := vmaccess.ResolveVerifiedVMItemPermission(
		ctx,
		h.Authz,
		h.PX,
		principalID,
		sourceItemID,
		authorization.CloneVM,
		true,
	)
	if reqErr != nil {
		return clonedVM{}, reqErr
	}

	return h.cloneVerifiedVMIntoFolder(ctx, source, sourceItemID, placement, targetNode, name, full, opts)
}

func (h *PodsHandler) cloneVerifiedVMIntoFolder(
	ctx context.Context,
	source vmactions.Target,
	sourceItemID uuid.UUID,
	placement inventory.FolderPlacement,
	targetNode string,
	name string,
	full bool,
	opts cloneVMOptions,
) (clonedVM, *httpx.RequestError) {
	release, err := h.acquireVMOperationSlot(ctx)
	if err != nil {
		return clonedVM{}, &httpx.RequestError{
			Status:      http.StatusServiceUnavailable,
			UserMessage: "VM operations are busy",
			Operation:   "acquire VM operation slot",
			Err:         err,
		}
	}
	defer release()

	opts.expectedUUID = uuid.New()
	started, reqErr := h.startAndWaitForVMClone(
		ctx, source, sourceItemID, targetNode, name, full, opts,
	)
	if reqErr != nil {
		return clonedVM{}, reqErr
	}
	newID := started.VMID
	if err := h.PX.SetVMUpstreamUUID(ctx, targetNode, newID, opts.expectedUUID); err != nil {
		return clonedVM{}, &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "failed to assign clone identity",
			Operation:   "assign pod clone identity",
			Err:         err,
		}
	}
	if err := h.PX.SyncVMPoolMembership(ctx, targetNode, newID, placement.PoolID); err != nil {
		return clonedVM{}, &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "failed to sync VM pool membership",
			Operation:   "sync pod clone pool membership",
			Err:         err,
		}
	}

	clonedItemID, err := h.Importer.SyncVM(ctx, placement.FolderID, targetNode, newID, proxmox.GuestQEMU, opts.expectedUUID)
	if err != nil {
		return clonedVM{}, &httpx.RequestError{
			Status:      http.StatusInternalServerError,
			UserMessage: "vm cloned in Proxmox but failed to sync inventory metadata",
			Operation:   "sync pod clone inventory metadata",
			Err:         err,
		}
	}

	if err := database.New(h.DB).RecordPodOperationInventory(ctx, database.RecordPodOperationInventoryParams{
		OperationID: podOperationID(ctx), Vmid: int32(newID), InventoryItemID: &clonedItemID,
	}); err != nil {
		return clonedVM{}, checkpointError(err)
	}
	clone := clonedVM{
		ExpectedUUID:    opts.expectedUUID,
		SourceItemID:    sourceItemID,
		InventoryItemID: clonedItemID,
		TargetNode:      targetNode,
		VMID:            newID,
		CloneTask:       started.CloneTask,
	}
	if opts.onSynced != nil {
		opts.onSynced(clone)
	}

	return clone, nil
}

func (h *PodsHandler) startAndWaitForVMClone(
	ctx context.Context,
	source vmactions.Target,
	sourceItemID uuid.UUID,
	targetNode string,
	name string,
	full bool,
	opts cloneVMOptions,
) (clonedVM, *httpx.RequestError) {
	conflictRetries := 0
	for {
		task, newID, reqErr := h.startVMClone(ctx, source, targetNode, name, full, opts)
		if reqErr != nil {
			return clonedVM{}, reqErr
		}

		started := clonedVM{
			ExpectedUUID: opts.expectedUUID,
			SourceItemID: sourceItemID,
			TargetNode:   targetNode,
			VMID:         newID,
			CloneTask:    task,
		}
		err := h.PX.WaitForTask(ctx, task.Node, task.UPID)
		if err == nil {
			if opts.onStarted != nil {
				opts.onStarted(started)
			}
			return started, nil
		}
		if opts.batch != nil && !errors.Is(err, proxmox.ErrOutcomeUnconfirmed) && proxmox.IsVMIDCreateConflict(err) {
			opts.batch.Quarantine(newID)
			if e := database.New(h.DB).DeletePodOperationVM(context.WithoutCancel(ctx), database.DeletePodOperationVMParams{OperationID: podOperationID(ctx), Vmid: int32(newID)}); e != nil {
				return clonedVM{}, checkpointError(e)
			}
			if conflictRetries < cloneTaskVMIDConflictRetryLimit {
				conflictRetries++
				log.Printf(
					"clone pod VM: quarantining VMID %d after Proxmox task conflict; retrying with another VMID (%d/%d): %v",
					newID,
					conflictRetries,
					cloneTaskVMIDConflictRetryLimit,
					err,
				)
				continue
			}
		}

		return clonedVM{}, &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "failed to clone VM",
			Operation:   "clone pod VM",
			Err:         err,
		}
	}
}

func (h *PodsHandler) startVMClone(
	ctx context.Context,
	source vmactions.Target,
	targetNode string,
	name string,
	full bool,
	opts cloneVMOptions,
) (proxmox.CloneTask, int, *httpx.RequestError) {
	startClone := func(task *proxmox.CloneTask) func(vmid int) error {
		return func(vmid int) error {
			q := database.New(h.DB)
			operationID := podOperationID(ctx)
			if err := q.RecordPodOperationVM(ctx, database.RecordPodOperationVMParams{
				OperationID: operationID, ExpectedUuid: opts.expectedUUID, SourceItemID: source.ItemID,
				Action: "clone", GuestType: string(proxmox.GuestQEMU), Node: targetNode, Vmid: int32(vmid), Name: name,
			}); err != nil {
				return err
			}
			var cloneErr error
			*task, cloneErr = h.PX.StartCloneVM(ctx, source.Node, source.VMID, vmid, name, full, targetNode)
			if proxmox.IsVMIDCreateConflict(cloneErr) {
				if err := q.DeletePodOperationVM(context.WithoutCancel(ctx), database.DeletePodOperationVMParams{OperationID: operationID, Vmid: int32(vmid)}); err != nil {
					return err
				}
			}
			if cloneErr != nil {
				return cloneErr
			}
			return q.RecordPodOperationTask(context.WithoutCancel(ctx), database.RecordPodOperationTaskParams{OperationID: operationID, Vmid: int32(vmid), TaskKind: "Clone", TaskNode: task.Node, TaskUpid: task.UPID})
		}
	}

	switch {
	case opts.requestedVMID != nil && opts.batch == nil:
		var task proxmox.CloneTask
		newID, err := h.Allocator.RunSingle(ctx, *opts.requestedVMID, startClone(&task))
		if err != nil {
			if errors.Is(err, vmidalloc.ErrVMIDUnavailable) {
				return proxmox.CloneTask{}, 0, &httpx.RequestError{
					Status:      http.StatusConflict,
					UserMessage: "vm id is already in use",
					Operation:   "allocate pod router clone vmid",
				}
			}
			return proxmox.CloneTask{}, 0, &httpx.RequestError{
				Status:      http.StatusBadGateway,
				UserMessage: "failed to clone VM",
				Operation:   "start pod clone",
				Err:         err,
			}
		}
		return task, newID, nil

	case opts.requestedVMID == nil && opts.batch != nil:
		var task proxmox.CloneTask
		newID, err := opts.batch.Claim(ctx, startClone(&task))
		if err != nil {
			if vmidalloc.IsRangeExhausted(err) {
				return proxmox.CloneTask{}, 0, &httpx.RequestError{
					Status:      http.StatusBadGateway,
					UserMessage: "no available VMID in the configured workflow range",
					Operation:   "allocate pod clone vmid",
					Err:         err,
				}
			}
			return proxmox.CloneTask{}, 0, &httpx.RequestError{
				Status:      http.StatusBadGateway,
				UserMessage: "failed to clone VM",
				Operation:   "start pod clone",
				Err:         err,
			}
		}
		return task, newID, nil

	default:
		return proxmox.CloneTask{}, 0, &httpx.RequestError{
			Status:      http.StatusInternalServerError,
			UserMessage: "failed to clone VM",
			Operation:   "start pod clone",
			Err:         errors.New("cloneVMOptions must set exactly one of batch or requestedVMID"),
		}
	}
}

func (h *PodsHandler) convertCloneToTemplate(ctx context.Context, clone clonedVM) *httpx.RequestError {
	release, err := h.acquireVMOperationSlot(ctx)
	if err != nil {
		return &httpx.RequestError{
			Status:      http.StatusServiceUnavailable,
			UserMessage: "VM operations are busy",
			Operation:   "acquire VM operation slot for template conversion",
			Err:         err,
		}
	}
	defer release()

	ctx = h.withPodVMTask(ctx, int32(clone.VMID), "Convert template")
	if err := h.PX.ConvertToTemplate(ctx, clone.TargetNode, clone.VMID); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusBadGateway,
			UserMessage: "failed to convert Pod VM clone to Pod Template VM",
			Operation:   "convert published pod VM clone to Pod Template VM",
			Err:         err,
		}
	}

	if err := h.Importer.RefreshVM(ctx, clone.InventoryItemID); err != nil {
		return &httpx.RequestError{
			Status:      http.StatusInternalServerError,
			UserMessage: "Pod VM clone converted in Proxmox but failed to update inventory metadata",
			Operation:   "update published pod VM clone Pod Template VM state",
			Err:         err,
		}
	}

	h.Service.NotifyInventoryChanged(ctx, clone.InventoryItemID)

	return nil
}

func (h *PodsHandler) cleanupPublishedPodTemplates(parent context.Context, templateItemIDs []uuid.UUID) {
	if len(templateItemIDs) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 60*time.Second)
	defer cancel()

	if reqErr := h.deletePublishedPodTemplates(ctx, templateItemIDs); reqErr != nil {
		log.Printf("publish cleanup: failed to delete orphaned Pod Template VMs: %s", reqErr.Error())
	}
}

func (h *PodsHandler) deletePublishedPodTemplates(ctx context.Context, templateItemIDs []uuid.UUID) *httpx.RequestError {
	for _, id := range templateItemIDs {
		if id == uuid.Nil || id == h.RouterTemplateItemID {
			continue
		}

		if err := h.deletePodVMByInventory(ctx, id, "Published template"); err != nil {
			return &httpx.RequestError{
				Status:      http.StatusBadGateway,
				UserMessage: "failed to delete replaced Pod Template VM",
				Operation:   "delete replaced published Pod Template VM",
				Err:         err,
			}
		}
		if err := h.Service.DeleteInventoryVM(ctx, id); err != nil {
			return &httpx.RequestError{
				Status:      http.StatusInternalServerError,
				UserMessage: "failed to delete replaced Pod Template VM metadata",
				Operation:   "delete replaced published Pod Template VM inventory item",
				Err:         err,
			}
		}
	}

	return nil
}
