package authorization

import (
	"context"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/nativeinventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const RollbackSnapshotVM Mask = 1 << 17
const MigrateVM Mask = 1 << 18

// NativeMask translates Proxmox privileges into the existing action menu. Proxmox
// performs the definitive checks, including additional privileges on target storage and pools.
func NativeMask(item nativeinventory.Item) Mask {
	var mask Mask
	if item.Kind == database.InventoryItemKindFolder {
		for p := range item.Privileges {
			switch p {
			case "Pool.Audit":
				mask |= View
			case "Pool.Allocate":
				mask |= DeleteFolder | MoveVM | RenameFolder | ManagePermissions
				if item.Privileges[p] != 0 {
					mask |= CreateFolder
				}
			case "VM.Allocate":
				mask |= CreateVM
			case "Permissions.Modify":
				mask |= ManagePermissions
			}
		}
		if item.GlobalVMAllocate {
			mask |= CreateVM
		}
		if item.RootPoolAllocate {
			mask |= CreateFolder
		}
		if item.Path == "/" {
			mask |= View
			mask &^= DeleteFolder | RenameFolder
			if !item.GlobalVMAllocate {
				mask &^= CreateVM
			}
			if !item.RootPoolAllocate {
				mask &^= CreateFolder
			}
		}
		return mask
	}
	for p := range item.Privileges {
		switch p {
		case "VM.Audit":
			mask |= View | ViewSnapshots
		case "VM.Allocate":
			mask |= DeleteVM | TemplateVM | ManagePermissions | MoveVM
		case "VM.Clone":
			mask |= CloneVM
		case "VM.Config.Options":
			mask |= RenameVM | EditVMHardware
		case "VM.Config.CPU", "VM.Config.Memory", "VM.Config.Disk", "VM.Config.Network", "VM.Config.HWType":
			mask |= EditVMHardware
		case "VM.Console":
			mask |= ConsoleVM
		case "VM.PowerMgmt":
			mask |= PowerVM
		case "VM.Snapshot":
			mask |= SnapshotVM
		case "VM.Snapshot.Rollback":
			mask |= RollbackSnapshotVM
		case "VM.Config.CDROM":
			mask |= EditVMHardware
		case "VM.Migrate":
			mask |= MigrateVM
		case "Permissions.Modify":
			mask |= ManagePermissions | MoveVM
		}
	}
	return mask
}

func (s *Service) nativeVMRecord(ctx context.Context, id uuid.UUID, pin bool) (VMRecord, error) {
	i, err := s.Native.Resolve(ctx, id)
	if err != nil {
		return VMRecord{}, err
	}
	if i.Vmid == nil {
		return VMRecord{}, pgx.ErrNoRows
	}
	uid := i.UpstreamUUID
	if i.ReferenceStatus != "" && i.ReferenceStatus != "present" && proxmox.IsVMIDOnlyIdentity(int(*i.Vmid), uid) {
		return VMRecord{}, proxmox.ErrVMIdentityMismatch
	}
	if pin {
		if proxmox.IsVMIDOnlyIdentity(int(*i.Vmid), uid) {
			return VMRecord{}, proxmox.ErrVMIdentityNotConfigured
		}
		uid, err = s.Native.PinGuest(ctx, i, uuid.Nil)
		if err != nil {
			return VMRecord{}, err
		}
	}
	return VMRecord{
		ProviderOnly:    uid == uuid.Nil,
		InventoryItemID: id,
		Node:            *i.Node,
		Vmid:            *i.Vmid,
		GuestType:       *i.GuestType,
		UpstreamUUID:    uid,
	}, nil
}
