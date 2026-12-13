package inventoryops

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/MaxwellCaron/kamino/internal/actionbatch"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
)

// folderResourceDeletionCallbacks lets runFolderResourceDeletion be exercised without a real client/DB.
type FolderResourceDeletionCallbacks struct {
	PreparePlan    func(ctx context.Context, plan inventory.FolderDeletionPlan, concurrency int) (inventory.FolderDeletionPlan, error)
	DeleteVM       func(ctx context.Context, vm inventory.FolderDeletionVM) error
	DeletePools    func(ctx context.Context, poolIDs []string) error
	DeleteMetadata func(ctx context.Context) error
}

// runFolderResourceDeletion deletes guests, then pools, then metadata in order — any failure stops it there.
func RunFolderResourceDeletion(
	ctx context.Context,
	plan inventory.FolderDeletionPlan,
	concurrency int,
	cbs FolderResourceDeletionCallbacks,
) error {
	if cbs.PreparePlan != nil {
		prepared, err := cbs.PreparePlan(ctx, plan, concurrency)
		if err != nil {
			return err
		}
		plan = prepared
	}

	if err := deleteFolderDeletionPlanVMs(ctx, plan.ProxmoxVMs, concurrency, cbs.DeleteVM); err != nil {
		return err
	}

	if len(plan.ProxmoxPools) > 0 {
		if err := cbs.DeletePools(ctx, plan.ProxmoxPools); err != nil {
			return err
		}
	}

	return cbs.DeleteMetadata(ctx)
}

type folderDeletionSafetyCallbacks struct {
	hasVMID     func(context.Context, int) (bool, error)
	listVMs     func(context.Context) ([]proxmox.VM, error)
	getIdentity func(context.Context, proxmox.GuestType, string, int) (*proxmox.VMIdentity, error)
}

func prepareFolderDeletionPlan(
	ctx context.Context,
	plan inventory.FolderDeletionPlan,
	concurrency int,
	cbs folderDeletionSafetyCallbacks,
) (inventory.FolderDeletionPlan, error) {
	if len(plan.ProxmoxVMs) == 0 && len(plan.ProxmoxPools) == 0 {
		return plan, nil
	}

	liveVMs, err := cbs.listVMs(ctx)
	if err != nil {
		return inventory.FolderDeletionPlan{}, fmt.Errorf("listing live Proxmox VMs: %w", err)
	}
	plannedGuests := make(map[int]bool, len(plan.ProxmoxVMs))
	for _, vm := range plan.ProxmoxVMs {
		plannedGuests[int(vm.VMID)] = true
	}
	liveByID := make(map[int]proxmox.VM, len(liveVMs))
	for _, vm := range liveVMs {
		liveByID[vm.VMID] = vm
		if slices.Contains(plan.ProxmoxPools, vm.Pool) && !plannedGuests[vm.VMID] {
			return inventory.FolderDeletionPlan{}, fmt.Errorf("pool %q contains VM %d outside this folder", vm.Pool, vm.VMID)
		}
	}

	remove := make([]bool, len(plan.ProxmoxVMs))
	results := actionbatch.RunBoundedActions(ctx, concurrency, plan.ProxmoxVMs, func(ctx context.Context, index int, planned inventory.FolderDeletionVM) error {
		live, listed := liveByID[int(planned.VMID)]
		if listed && (proxmox.GuestTypeFromVMType(live.Type) != proxmox.GuestType(planned.GuestType) || live.Pool != planned.ObservedPool) {
			return fmt.Errorf("VM %d placement or identity changed; review the inventory before deleting", planned.VMID)
		}
		if listed {
			planned.Node = live.Node
		}
		identity, err := cbs.getIdentity(ctx, proxmox.GuestType(planned.GuestType), planned.Node, int(planned.VMID))
		if err != nil {
			if !listed && proxmox.IsMissingGuestConfig(err, proxmox.GuestType(planned.GuestType), planned.Node, int(planned.VMID)) {
				exists, checkErr := cbs.hasVMID(ctx, int(planned.VMID))
				if checkErr != nil {
					return fmt.Errorf("checking VM %d across the cluster: %w", planned.VMID, checkErr)
				}
				if exists {
					return fmt.Errorf("VM %d is still present elsewhere in the cluster", planned.VMID)
				}
				return nil
			}
			return fmt.Errorf("verifying VM %d on %s identity: %w", planned.VMID, planned.Node, err)
		}
		if identity == nil || identity.UpstreamUUID != planned.UpstreamUUID {
			return fmt.Errorf("VM %d on %s identity no longer matches Kamino", planned.VMID, planned.Node)
		}

		if !listed {
			return fmt.Errorf("live placement of VM %d could not be verified", planned.VMID)
		}
		remove[index] = true
		return nil
	})

	var verifyErrs []error
	for _, result := range results {
		if result != nil {
			verifyErrs = append(verifyErrs, result)
		}
	}
	if len(verifyErrs) > 0 {
		return inventory.FolderDeletionPlan{}, errors.Join(verifyErrs...)
	}

	prepared := plan
	prepared.ProxmoxVMs = make([]inventory.FolderDeletionVM, 0, len(plan.ProxmoxVMs))
	for i, ok := range remove {
		if ok {
			vm := plan.ProxmoxVMs[i]
			vm.Node = liveByID[int(vm.VMID)].Node
			vm.IsTemplate = liveByID[int(vm.VMID)].IsTemplate()
			prepared.ProxmoxVMs = append(prepared.ProxmoxVMs, vm)
		}
	}

	return prepared, nil
}

func deleteFolderDeletionPlanVMs(
	ctx context.Context,
	vms []inventory.FolderDeletionVM,
	concurrency int,
	deleteVM func(ctx context.Context, vm inventory.FolderDeletionVM) error,
) error {
	if len(vms) == 0 {
		return nil
	}

	results := actionbatch.RunBoundedActions(ctx, concurrency, vms, func(ctx context.Context, index int, vm inventory.FolderDeletionVM) error {
		return deleteVM(ctx, vm)
	})

	var errs []error
	for i, result := range results {
		if result == nil {
			continue
		}
		vm := vms[i]
		kind := "VM"
		if vm.IsTemplate {
			kind = "template"
		}
		errs = append(errs, fmt.Errorf("delete %s %q (node=%s vmid=%d): %w", kind, vm.Name, vm.Node, vm.VMID, result))
	}
	if len(errs) == 0 {
		return nil
	}
	return errors.Join(errs...)
}

// proxmoxFolderResourceDeleteVM deletes one guest, treating an already-missing guest as success.
func ProxmoxFolderResourceDeleteVM(px *proxmox.Client) func(ctx context.Context, vm inventory.FolderDeletionVM) error {
	return func(ctx context.Context, vm inventory.FolderDeletionVM) error {
		return px.DeleteVMStopped(ctx, proxmox.GuestType(vm.GuestType), vm.Node, int(vm.VMID))
	}
}

// proxmoxFolderResourceDeletionCallbacks wires runFolderResourceDeletion to a real Proxmox client.
func ProxmoxFolderResourceDeletionCallbacks(
	px *proxmox.Client,

	deleteMetadata func(ctx context.Context) error,
) FolderResourceDeletionCallbacks {
	return FolderResourceDeletionCallbacks{
		PreparePlan:    ProxmoxFolderDeletionPlanPreparer(px),
		DeleteVM:       ProxmoxFolderResourceDeleteVM(px),
		DeletePools:    px.DeletePools,
		DeleteMetadata: deleteMetadata,
	}
}

func ProxmoxFolderDeletionPlanPreparer(
	px *proxmox.Client,

) func(context.Context, inventory.FolderDeletionPlan, int) (inventory.FolderDeletionPlan, error) {
	return func(ctx context.Context, plan inventory.FolderDeletionPlan, concurrency int) (inventory.FolderDeletionPlan, error) {
		return prepareFolderDeletionPlan(ctx, plan, concurrency, folderDeletionSafetyCallbacks{
			listVMs:     px.GetVMs,
			hasVMID:     px.ClusterHasVMID,
			getIdentity: px.GetVMIdentity,
		})
	}
}
