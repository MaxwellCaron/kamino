package authorization

import (
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/nativeinventory"
)

func TestNativeActionMenuUsesIndependentPrivileges(t *testing.T) {
	guest := nativeinventory.Item{GetInventoryItemWithPermissionsRow: database.GetInventoryItemWithPermissionsRow{Kind: database.InventoryItemKindVm}, Privileges: map[string]int{"VM.Audit": 0, "VM.Snapshot.Rollback": 0}}
	mask := NativeMask(guest)
	if !mask.Has(View|ViewSnapshots|RollbackSnapshotVM) || mask.Has(PowerVM) || mask.Has(SnapshotVM) || mask.Has(MigrateVM) {
		t.Fatalf("unexpected permissions for read + rollback: %d", mask)
	}
	guest.Privileges = map[string]int{"VM.Snapshot": 0, "VM.Migrate": 0}
	mask = NativeMask(guest)
	if !mask.Has(SnapshotVM|MigrateVM) || mask.Has(RollbackSnapshotVM) {
		t.Fatalf("snapshot and migration grants: %d", mask)
	}
	pool := nativeinventory.Item{Path: "/pool/Lab", GetInventoryItemWithPermissionsRow: database.GetInventoryItemWithPermissionsRow{Kind: database.InventoryItemKindFolder}, Privileges: map[string]int{"Pool.Allocate": 0}}
	mask = NativeMask(pool)
	if mask.Has(CreateFolder) || !mask.Has(DeleteFolder) {
		t.Fatalf("nonpropagating allocation grant: %d", mask)
	}
}
