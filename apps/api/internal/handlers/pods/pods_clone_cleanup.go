package pods

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/inventoryops"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

type failedPodProvisionCleanupCallbacks struct {
	waitCloneTask     func(ctx context.Context, node, upid string) error
	deleteProxmoxVM   func(ctx context.Context, node string, vmid int) error
	deleteInventoryVM func(ctx context.Context, itemID uuid.UUID) error

	// Folder-plan phase catches recorded guests/pools not in the created map.
	buildFolderPlan        func(ctx context.Context, folderID uuid.UUID) (inventory.FolderDeletionPlan, error)
	prepareFolderPlan      func(ctx context.Context, plan inventory.FolderDeletionPlan, concurrency int) (inventory.FolderDeletionPlan, error)
	deleteFolderResourceVM func(ctx context.Context, vm inventory.FolderDeletionVM) error
	deletePools            func(ctx context.Context, poolIDs []string) error

	deleteFolder func(ctx context.Context, folderID uuid.UUID) error
}

func runFailedPodProvisionCleanup(
	ctx context.Context,
	folderID uuid.UUID,
	created map[int]clonedVM,
	concurrency int,
	cbs failedPodProvisionCleanupCallbacks,
) error {
	vmids := make([]int, 0, len(created))
	for vmid := range created {
		vmids = append(vmids, vmid)
	}
	slices.Sort(vmids)

	var (
		mu            sync.Mutex
		proxmoxErrs   []error
		inventoryErrs []error
		proxmoxFailed bool
	)

	group := new(errgroup.Group)
	group.SetLimit(concurrency)

	for _, vmid := range vmids {
		clone := created[vmid]
		group.Go(func() error {
			if clone.CloneTask.UPID != "" && cbs.waitCloneTask != nil {
				if err := cbs.waitCloneTask(ctx, clone.CloneTask.Node, clone.CloneTask.UPID); err != nil {
					mu.Lock()
					proxmoxErrs = append(proxmoxErrs, fmt.Errorf(
						"wait for clone task %s on %s: %w",
						clone.CloneTask.UPID,
						clone.CloneTask.Node,
						err,
					))
					proxmoxFailed = true
					mu.Unlock()
					return nil
				}
			}

			if err := cbs.deleteProxmoxVM(ctx, clone.TargetNode, clone.VMID); err != nil {
				mu.Lock()
				proxmoxFailed = true
				proxmoxErrs = append(proxmoxErrs, fmt.Errorf("delete Proxmox VM %d on %s: %w", clone.VMID, clone.TargetNode, err))
				mu.Unlock()
				return nil
			}
			if clone.InventoryItemID != uuid.Nil {
				if err := cbs.deleteInventoryVM(ctx, clone.InventoryItemID); err != nil {
					mu.Lock()
					inventoryErrs = append(inventoryErrs, fmt.Errorf("delete inventory item %s: %w", clone.InventoryItemID, err))
					mu.Unlock()
				}
			}
			return nil
		})
	}

	_ = group.Wait()

	if proxmoxFailed {
		return errors.Join(append(proxmoxErrs, inventoryErrs...)...)
	}

	if folderID == uuid.Nil {
		return errors.Join(inventoryErrs...)
	}

	plan, err := cbs.buildFolderPlan(ctx, folderID)
	if err != nil {
		return errors.Join(append(inventoryErrs, fmt.Errorf("build folder deletion plan for %s: %w", folderID, err))...)
	}

	resourceErr := inventoryops.RunFolderResourceDeletion(ctx, plan, concurrency, inventoryops.FolderResourceDeletionCallbacks{
		PreparePlan: cbs.prepareFolderPlan,
		DeleteVM:    cbs.deleteFolderResourceVM,
		DeletePools: cbs.deletePools,
		DeleteMetadata: func(ctx context.Context) error {
			return cbs.deleteFolder(ctx, folderID)
		},
	})
	if resourceErr != nil {
		return errors.Join(append(inventoryErrs, fmt.Errorf("delete target folder %s: %w", folderID, resourceErr))...)
	}

	return errors.Join(inventoryErrs...)
}

func (h *PodsHandler) cleanupFailedPodProvision(parent context.Context, folderID uuid.UUID, created map[int]clonedVM) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 60*time.Second)
	defer cancel()

	id := podOperationID(ctx)
	q := database.New(h.DB)
	if id != uuid.Nil {
		intended, err := q.ListPodOperationVMs(ctx, id)
		if err != nil {
			log.Printf("check pod operation %s before cleanup: %v", id, err)
			return
		}
		for _, vm := range intended {
			if vm.TaskUpid != "" && vm.TaskKind != "Clone" {
				status, err := h.PX.GetTaskStatus(ctx, vm.TaskNode, vm.TaskUpid)
				if err != nil || status.Status != "stopped" {
					log.Printf("retaining pod operation %s: VM %d task outcome unconfirmed", id, vm.Vmid)
					return
				}
			}
			if vm.Action == "clone" && created[int(vm.Vmid)].ExpectedUUID != vm.ExpectedUuid {
				// A submission may have reached Proxmox without returning a task handle.
				// Its allocation and folder must survive until the outcome is known.
				log.Printf("retaining pod operation %s: VM %d outcome unconfirmed", id, vm.Vmid)
				return
			}
		}
	}
	cbs := failedPodProvisionCleanupCallbacks{
		waitCloneTask: h.PX.WaitForTask,
		deleteProxmoxVM: func(ctx context.Context, node string, vmid int) error {
			if _, err := proxmox.VerifyVMIdentity(ctx, h.PX, proxmox.GuestQEMU, node, vmid, created[vmid].ExpectedUUID); err != nil {
				return err
			}
			return h.deleteClonedPodProxmoxVM(h.withPodVMTask(ctx, int32(vmid), "Clean up VM"), node, vmid)
		},
		deleteInventoryVM: h.Service.DeleteInventoryVM,
		deleteFolder:      h.Service.DeleteFolder,
	}
	if folderID != uuid.Nil {
		cbs.buildFolderPlan = func(ctx context.Context, folder uuid.UUID) (inventory.FolderDeletionPlan, error) {
			plan, err := h.Service.BuildFolderDeletionPlan(ctx, folder)
			if err != nil {
				return plan, err
			}
			for _, vm := range plan.ProxmoxVMs {
				if created[int(vm.VMID)].ExpectedUUID != vm.UpstreamUUID {
					return inventory.FolderDeletionPlan{}, fmt.Errorf("folder contains VM %d outside this operation", vm.VMID)
				}
			}
			return plan, nil
		}
		cbs.prepareFolderPlan = inventoryops.ProxmoxFolderDeletionPlanPreparer(h.PX)
		cbs.deleteFolderResourceVM = inventoryops.ProxmoxFolderResourceDeleteVM(h.PX)
		cbs.deletePools = h.PX.DeletePools
	}

	if err := runFailedPodProvisionCleanup(ctx, folderID, created, h.vmOperationConcurrencyLimit(), cbs); err != nil {
		log.Printf("clone cleanup: pod-provision cleanup incomplete for folder %s: %v", folderID, err)
		return
	}
	// Reclones may have already removed previous members; retain these for review.
	if folderID != uuid.Nil && id != uuid.Nil {
		if err := q.EndPodOperation(ctx, id); err != nil {
			log.Printf("complete pod cleanup %s: %v", id, err)
		}
	}
}

func (h *PodsHandler) cleanupPublishClones(ctx context.Context, created map[int]clonedVM) {
	h.cleanupFailedPodProvision(ctx, uuid.Nil, created)
}
