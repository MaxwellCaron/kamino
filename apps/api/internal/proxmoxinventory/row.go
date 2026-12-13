package proxmoxinventory

import (
	"github.com/MaxwellCaron/kamino/database"
	"github.com/google/uuid"
)

type Row struct {
	ID               uuid.UUID
	ParentID         *uuid.UUID
	Kind             database.InventoryItemKind
	Name             string
	Description      *string
	DirectVmLimit    *int32
	EffectiveVmLimit int32
	VmCount          int32
	Node             *string
	Vmid             *int32
	GuestType        *string
	IsTemplate       *bool
	Notes            *string
	CpuCount         *int32
	MemoryMb         *int32
	DiskGb           *float64
	AllowedMask      int64
}
