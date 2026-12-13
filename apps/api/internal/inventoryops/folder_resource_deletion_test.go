package inventoryops

import (
	"context"
	"testing"

	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

func TestFolderDeletionRequiresCurrentProviderPlacement(t *testing.T) {
	id := uuid.New()
	vm := inventory.FolderDeletionVM{Node: "node1", VMID: 101, GuestType: "qemu", UpstreamUUID: id, ObservedPool: "lab"}
	for _, tt := range []struct {
		name, node, pool string
		identity         uuid.UUID
		wantErr          bool
	}{
		{"verified", "node1", "lab", id, false},
		{"outside pool", "node1", "elsewhere", id, true},
		{"migrated", "node2", "lab", id, false},
		{"replacement", "node1", "lab", uuid.New(), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := prepareFolderDeletionPlan(context.Background(), inventory.FolderDeletionPlan{ProxmoxVMs: []inventory.FolderDeletionVM{vm}}, 1, folderDeletionSafetyCallbacks{
				listVMs: func(context.Context) ([]proxmox.VM, error) {
					return []proxmox.VM{{Node: tt.node, VMID: 101, Pool: tt.pool, Type: "qemu"}}, nil
				},
				getIdentity: func(_ context.Context, _ proxmox.GuestType, node string, _ int) (*proxmox.VMIdentity, error) {
					if node != tt.node {
						t.Errorf("read identity on %s, want %s", node, tt.node)
					}
					return &proxmox.VMIdentity{UpstreamUUID: tt.identity}, nil
				},
			})
			if (err != nil) != tt.wantErr || (!tt.wantErr && (len(plan.ProxmoxVMs) != 1 || plan.ProxmoxVMs[0].Node != tt.node)) {
				t.Fatalf("plan=%v, err=%v", plan, err)
			}
		})
	}
}
