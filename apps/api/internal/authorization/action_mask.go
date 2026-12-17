package authorization

import (
	"context"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const RollbackSnapshotVM Mask = 1 << 17
const MigrateVM Mask = 1 << 18

// ActionMask translates Proxmox privileges into the existing action menu. Proxmox
// performs the definitive checks, including additional privileges on target storage and pools.
func ActionMask(item proxmoxinventory.Item) Mask {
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
		_, allocate := item.Privileges["Pool.Allocate"]
		_, modify := item.Privileges["Permissions.Modify"]
		if allocate && modify {
			mask |= MoveFolder
		}
		if item.RootPoolAllocate {
			mask |= CreateFolder
		}
		if item.Path == "/" {
			mask |= View
			mask &^= DeleteFolder | RenameFolder | MoveFolder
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

func (s *Service) resolveVMRecord(ctx context.Context, id uuid.UUID, pin bool) (VMRecord, error) {
	i, err := s.Resources.Resolve(ctx, id)
	if err != nil {
		return VMRecord{}, err
	}
	if i.Vmid == nil {
		return VMRecord{}, pgx.ErrNoRows
	}
	if i.PinnedGuestType != "" && i.PinnedGuestType != *i.GuestType {
		return VMRecord{}, proxmox.ErrVMIdentityMismatch
	}
	uid := i.UpstreamUUID
	if proxmox.IsVMIDOnlyIdentity(int(*i.Vmid), uid) {
		return VMRecord{}, proxmox.ErrVMIdentityNotConfigured
	}
	if pin {
		uid, err = s.Resources.PinGuest(ctx, i, uuid.Nil)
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
