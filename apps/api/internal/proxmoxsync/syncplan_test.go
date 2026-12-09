package proxmoxsync

import (
	"errors"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/inventory/poolmapping"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

// Complete minimal cluster-list fixtures with matching read-only configuration observations.
func computeFixtureDiff(vms []proxmox.VM, rows []database.GetAllInventoryItemsRow, blockers func(uuid.UUID) ([]string, error)) (SyncDiff, error) {
	observations := make([]guestObservation, 0, len(vms))
	for i := range rows {
		if rows[i].Vmid == nil {
			continue
		}
		if rows[i].ObservationStatus == nil {
			rows[i].ObservationStatus = new("present")
		}
		if rows[i].GuestType == nil {
			rows[i].GuestType = new("qemu")
		}
		if rows[i].UpstreamUuid == nil {
			rows[i].UpstreamUuid = new(uuid.New())
		}
		if rows[i].CpuCount == nil {
			rows[i].CpuCount = new(int32(0))
		}
		if rows[i].MemoryMb == nil {
			rows[i].MemoryMb = new(int32(0))
		}
	}
	for _, vm := range vms {
		if vm.Type == "" {
			vm.Type = "qemu"
		}
		summary := &proxmox.VMConfigSummary{Name: vm.Name, IsTemplate: vm.IsTemplate(), UpstreamUUID: uuid.New()}
		for _, row := range rows {
			if row.Vmid != nil && int(*row.Vmid) == vm.VMID {
				summary.UpstreamUUID = *row.UpstreamUuid
				summary.CPUCount = *row.CpuCount
				summary.MemoryMB = *row.MemoryMb
			}
		}
		observations = append(observations, guestObservation{VM: vm, summary: summary})
	}
	return computeSyncDiff(observations, rows, blockers)
}

func TestComputeSyncDiff(t *testing.T) {
	itemID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	parentID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	rootID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	poolFolderID := uuid.MustParse("44444444-4444-4444-4444-444444444444")

	nodePve1 := "pve1"
	nodePve2 := "pve2"
	vmid100 := int32(100)

	dbVM := func(id uuid.UUID, node string, vmid int32, name string, isTemplate bool, guestType string) database.GetAllInventoryItemsRow {
		tmpl := isTemplate
		gt := guestType
		return database.GetAllInventoryItemsRow{
			ID:         id,
			ParentID:   &parentID,
			Kind:       database.InventoryItemKindVm,
			Name:       name,
			Node:       &node,
			Vmid:       &vmid,
			GuestType:  &gt,
			IsTemplate: &tmpl,
		}
	}

	noopBlockers := func(uuid.UUID) ([]string, error) { return nil, nil }

	tests := []struct {
		name       string
		vms        []proxmox.VM
		dbRows     []database.GetAllInventoryItemsRow
		blockersFn func(id uuid.UUID) ([]string, error)
		want       SyncDiff
		wantErr    bool
	}{
		{
			name:       "empty both sides",
			vms:        nil,
			dbRows:     nil,
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 0,
			},
		},
		{
			name: "add vm present in proxmox absent from db",
			vms: []proxmox.VM{{
				Node: "pve1", VMID: 100, Name: "new-vm", Pool: "students",
				Type: "qemu", Template: 0,
			}},
			dbRows:     nil,
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Adds: []SyncChange{{
					ID: "pve1/100", Kind: SyncChangeAdd,
					Node: "pve1", VMID: 100, Name: "new-vm",
					IsTemplate: false, GuestType: "qemu", Pool: "students",
					Actionable: true,
				}},
			},
		},
		{
			name:   "empty proxmox with db vms suppresses removes",
			vms:    nil,
			dbRows: []database.GetAllInventoryItemsRow{dbVM(itemID, nodePve1, vmid100, "gone-vm", false, "qemu")},
			blockersFn: func(id uuid.UUID) ([]string, error) {
				t.Fatal("blockersFn should not be called when removes are suppressed")
				return nil, nil
			},
			want: SyncDiff{
				ProxmoxVMCount: 0,
				Warning: "Proxmox returned zero VMs. This may indicate a connectivity problem. " +
					"Removals are suppressed until Proxmox reports live inventory.",
			},
		},
		{
			name: "remove removable",
			vms:  []proxmox.VM{{Node: "pve1", VMID: 200, Name: "other", Type: "qemu"}},
			dbRows: []database.GetAllInventoryItemsRow{
				dbVM(itemID, nodePve1, vmid100, "gone-vm", false, "qemu"),
			},
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Adds: []SyncChange{{
					ID: "pve1/200", Kind: SyncChangeAdd,
					Node: "pve1", VMID: 200, Name: "other",
					GuestType: "qemu", Actionable: true,
				}},
				Removes: []SyncChange{{
					ID: "pve1/100", Kind: SyncChangeRemove,
					Node: "pve1", VMID: 100, Name: "gone-vm",
					GuestType:  "qemu",
					Actionable: true, ItemID: itemID, ParentID: &parentID,
				}},
			},
		},
		{
			name: "remove blocked",
			vms:  []proxmox.VM{{Node: "pve1", VMID: 200, Name: "other", Type: "qemu"}},
			dbRows: []database.GetAllInventoryItemsRow{
				dbVM(itemID, nodePve1, vmid100, "blocked-vm", false, "qemu"),
			},
			blockersFn: func(uuid.UUID) ([]string, error) {
				return []string{"has active clone"}, nil
			},
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Adds: []SyncChange{{
					ID: "pve1/200", Kind: SyncChangeAdd,
					Node: "pve1", VMID: 200, Name: "other",
					GuestType: "qemu", Actionable: true,
				}},
				Removes: []SyncChange{{
					ID: "pve1/100", Kind: SyncChangeRemove,
					Node: "pve1", VMID: 100, Name: "blocked-vm",
					GuestType:  "qemu",
					Actionable: false, Blockers: []string{"has active clone"},
					ItemID: itemID, ParentID: &parentID,
				}},
			},
		},
		{
			name: "blockersFn error propagates",
			vms:  []proxmox.VM{{Node: "pve1", VMID: 200, Name: "other", Type: "qemu"}},
			dbRows: []database.GetAllInventoryItemsRow{
				dbVM(itemID, nodePve1, vmid100, "gone-vm", false, "qemu"),
			},
			blockersFn: func(uuid.UUID) ([]string, error) {
				return nil, errors.New("db unavailable")
			},
			wantErr: true,
		},
		{
			name: "update name change",
			vms:  []proxmox.VM{{Node: "pve1", VMID: 100, Name: "renamed", Type: "qemu"}},
			dbRows: []database.GetAllInventoryItemsRow{
				dbVM(itemID, nodePve1, vmid100, "old-name", false, "qemu"),
			},
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Updates: []SyncChange{{
					ID: "pve1/100", Kind: SyncChangeUpdate,
					Node: "pve1", VMID: 100, Name: "renamed",
					GuestType: "qemu", Actionable: true,
					Fields: []SyncFieldChange{{
						Field: "name", From: "old-name", To: "renamed",
					}},
					ItemID: itemID, ParentID: &parentID,
				}},
			},
		},
		{
			name: "update template flag change",
			vms:  []proxmox.VM{{Node: "pve1", VMID: 100, Name: "tpl-vm", Template: 1, Type: "qemu"}},
			dbRows: []database.GetAllInventoryItemsRow{
				dbVM(itemID, nodePve1, vmid100, "tpl-vm", false, "qemu"),
			},
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Updates: []SyncChange{{
					ID: "pve1/100", Kind: SyncChangeUpdate,
					Node: "pve1", VMID: 100, Name: "tpl-vm", IsTemplate: true,
					GuestType: "qemu", Actionable: true,
					Fields: []SyncFieldChange{{
						Field: "template", From: "false", To: "true",
					}},
					ItemID: itemID, ParentID: &parentID,
				}},
			},
		},
		{
			name: "update pool placement change",
			vms: []proxmox.VM{{
				Node: "pve1", VMID: 100, Name: "pooled-vm", Type: "qemu", Pool: "live-pool",
			}},
			dbRows: []database.GetAllInventoryItemsRow{
				{
					ID: rootID, Kind: database.InventoryItemKindFolder, Name: poolmapping.RootFolderName,
				},
				{
					ID: poolFolderID, ParentID: &rootID,
					Kind: database.InventoryItemKindFolder, Name: "old-pool",
				},
				{
					ID: itemID, ParentID: &poolFolderID,
					Kind: database.InventoryItemKindVm, Name: "pooled-vm", ObservedPoolID: new("old-pool"),
					Node: new("pve1"), Vmid: new(int32(100)),
					GuestType: new("qemu"), IsTemplate: new(false),
				},
			},
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Updates: []SyncChange{{
					ID: "pve1/100", Kind: SyncChangeUpdate,
					Node: "pve1", VMID: 100, Name: "pooled-vm",
					GuestType: "qemu", Actionable: true,
					Fields: []SyncFieldChange{{
						Field: "pool", From: "old-pool", To: "live-pool",
					}},
					ItemID: itemID, ParentID: &poolFolderID, Pool: "live-pool",
				}},
			},
		},
		{
			name: "no-op identical vm",
			vms:  []proxmox.VM{{Node: "pve1", VMID: 100, Name: "same", Template: 0, Type: "qemu"}},
			dbRows: []database.GetAllInventoryItemsRow{
				dbVM(itemID, nodePve1, vmid100, "same", false, "qemu"),
			},
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
			},
		},
		{
			name: "lxc add present in proxmox absent from db",
			vms: []proxmox.VM{{
				Node: "pve1", VMID: 616, Name: "CT 616", Type: "lxc",
			}},
			dbRows:     nil,
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Adds: []SyncChange{{
					ID: "pve1/616", Kind: SyncChangeAdd,
					Node: "pve1", VMID: 616, Name: "CT 616",
					GuestType: "lxc", Actionable: true,
				}},
			},
		},
		{
			name: "lxc hostname changed",
			vms:  []proxmox.VM{{Node: "pve1", VMID: 616, Name: "renamed-ct", Type: "lxc"}},
			dbRows: []database.GetAllInventoryItemsRow{
				dbVM(itemID, nodePve1, 616, "old-ct-name", false, "lxc"),
			},
			blockersFn: noopBlockers,
			want: SyncDiff{
				ProxmoxVMCount: 1,
				Updates: []SyncChange{{
					ID: "pve1/616", Kind: SyncChangeUpdate,
					Node: "pve1", VMID: 616, Name: "renamed-ct",
					GuestType: "lxc", Actionable: true,
					Fields: []SyncFieldChange{{
						Field: "name", From: "old-ct-name", To: "renamed-ct",
					}},
					ItemID: itemID, ParentID: &parentID,
				}},
			},
		},
		{
			name:       "node move preserves the item in one update",
			vms:        []proxmox.VM{{Node: nodePve2, VMID: 100, Name: "moved", Type: "qemu"}},
			dbRows:     []database.GetAllInventoryItemsRow{dbVM(itemID, nodePve1, vmid100, "moved", false, "qemu")},
			blockersFn: noopBlockers,
			want:       SyncDiff{ProxmoxVMCount: 1, Updates: []SyncChange{{ID: "pve2/100", Kind: SyncChangeUpdate, Node: nodePve2, VMID: 100, Name: "moved", GuestType: "qemu", Actionable: true, ItemID: itemID, ParentID: &parentID, Fields: []SyncFieldChange{{Field: "node", From: nodePve1, To: nodePve2}}}}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := computeFixtureDiff(tc.vms, tc.dbRows, tc.blockersFn)
			if tc.wantErr {
				if err == nil {
					t.Fatal("computeSyncDiff() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("computeSyncDiff() error = %v", err)
			}

			assertSyncDiffEqual(t, tc.want, got)
		})
	}
}

func TestComputeSyncDiffBlockersFnCallDiscipline(t *testing.T) {
	itemID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	parentID := uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	node := "pve1"
	vmid := int32(100)
	isTemplate := false

	dbRow := database.GetAllInventoryItemsRow{
		ID:         itemID,
		ParentID:   &parentID,
		Kind:       database.InventoryItemKindVm,
		Name:       "stale",
		Node:       &node,
		Vmid:       &vmid,
		IsTemplate: &isTemplate,
	}

	var called []uuid.UUID
	blockersFn := func(id uuid.UUID) ([]string, error) {
		called = append(called, id)
		return nil, nil
	}

	vms := []proxmox.VM{
		{Node: "pve1", VMID: 100, Name: "updated"},
		{Node: "pve1", VMID: 200, Name: "brand-new"},
	}
	existingID := uuid.MustParse("cccccccc-cccc-cccc-cccc-cccccccccccc")
	dbRows := []database.GetAllInventoryItemsRow{
		dbRow,
		{
			ID:         existingID,
			ParentID:   &parentID,
			Kind:       database.InventoryItemKindVm,
			Name:       "same",
			Node:       new("pve1"),
			Vmid:       new(int32(200)),
			IsTemplate: &isTemplate,
		},
	}

	_, err := computeFixtureDiff(vms, dbRows, blockersFn)
	if err != nil {
		t.Fatalf("computeSyncDiff() error = %v", err)
	}

	if len(called) != 0 {
		t.Fatalf("blockersFn called %d times, want 0 (no removes when only updates/adds)", len(called))
	}

	// Now include a DB-only VM to trigger a remove call.
	dbRows = append(dbRows, database.GetAllInventoryItemsRow{
		ID:         uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd"),
		ParentID:   &parentID,
		Kind:       database.InventoryItemKindVm,
		Name:       "orphan",
		Node:       new("pve1"),
		Vmid:       new(int32(300)),
		IsTemplate: &isTemplate,
	})

	orphanID := uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd")
	called = nil

	_, err = computeFixtureDiff(vms, dbRows, blockersFn)
	if err != nil {
		t.Fatalf("computeSyncDiff() error = %v", err)
	}

	if len(called) != 1 {
		t.Fatalf("blockersFn called %d times, want 1", len(called))
	}
	if called[0] != orphanID {
		t.Fatalf("blockersFn called with %s, want %s", called[0], orphanID)
	}
}

func assertSyncDiffEqual(t *testing.T, want, got SyncDiff) {
	t.Helper()

	if got.ProxmoxVMCount != want.ProxmoxVMCount {
		t.Errorf("ProxmoxVMCount = %d, want %d", got.ProxmoxVMCount, want.ProxmoxVMCount)
	}
	if got.Warning != want.Warning {
		t.Errorf("Warning = %q, want %q", got.Warning, want.Warning)
	}

	assertSyncChangesEqual(t, "Adds", want.Adds, got.Adds)
	assertSyncChangesEqual(t, "Removes", want.Removes, got.Removes)
	assertSyncChangesEqual(t, "Updates", want.Updates, got.Updates)
}

func assertSyncChangesEqual(t *testing.T, label string, want, got []SyncChange) {
	t.Helper()

	if len(want) != len(got) {
		t.Fatalf("%s: len = %d, want %d\ngot:  %+v\nwant: %+v", label, len(got), len(want), got, want)
	}

	for i := range want {
		w, g := want[i], got[i]
		if w.ID != g.ID || w.Kind != g.Kind || w.Node != g.Node || w.VMID != g.VMID ||
			w.Name != g.Name || w.IsTemplate != g.IsTemplate || w.GuestType != g.GuestType || w.Pool != g.Pool ||
			w.Actionable != g.Actionable || w.ItemID != g.ItemID {
			t.Errorf("%s[%d]: change mismatch\ngot:  %+v\nwant: %+v", label, i, g, w)
		}
		if len(w.Blockers) != len(g.Blockers) {
			t.Errorf("%s[%d].Blockers len = %d, want %d", label, i, len(g.Blockers), len(w.Blockers))
			continue
		}
		for j := range w.Blockers {
			if g.Blockers[j] != w.Blockers[j] {
				t.Errorf("%s[%d].Blockers[%d] = %q, want %q", label, i, j, g.Blockers[j], w.Blockers[j])
			}
		}
		if len(w.Fields) != len(g.Fields) {
			t.Errorf("%s[%d].Fields len = %d, want %d", label, i, len(g.Fields), len(w.Fields))
			continue
		}
		for j := range w.Fields {
			if g.Fields[j] != w.Fields[j] {
				t.Errorf("%s[%d].Fields[%d] = %+v, want %+v", label, i, j, g.Fields[j], w.Fields[j])
			}
		}
		if (w.ParentID == nil) != (g.ParentID == nil) {
			t.Errorf("%s[%d].ParentID nil mismatch", label, i)
		} else if w.ParentID != nil && *w.ParentID != *g.ParentID {
			t.Errorf("%s[%d].ParentID = %s, want %s", label, i, *g.ParentID, *w.ParentID)
		}
	}
}

func TestSortSyncChangesOrdersByIDLexically(t *testing.T) {
	changes := []SyncChange{
		{ID: "pve1/200"},
		{ID: "pve1/100"},
	}

	sortSyncChanges(changes)

	if changes[0].ID != "pve1/100" || changes[1].ID != "pve1/200" {
		t.Fatalf("expected lexical order pve1/100, pve1/200, got %v, %v", changes[0].ID, changes[1].ID)
	}
}

func TestNonNilSyncChangesKeepsJSONArraysNonNull(t *testing.T) {
	if got := nonNilSyncChanges(nil); got == nil || len(got) != 0 {
		t.Fatalf("nonNilSyncChanges(nil) = %v, want non-nil empty slice", got)
	}

	existing := []SyncChange{{ID: "pve1/100"}}
	if got := nonNilSyncChanges(existing); len(got) != 1 {
		t.Fatalf("nonNilSyncChanges(existing) = %v, want the same slice", got)
	}
}

func TestConfigAndIdentityDrift(t *testing.T) {
	vm := proxmox.VM{Node: "pve1", VMID: 100, Name: "guest", Type: "qemu", Pool: "operator-pool"}
	id := uuid.New()
	row := database.GetAllInventoryItemsRow{
		ID: uuid.New(), Vmid: new(int32(vm.VMID)), Node: &vm.Node, GuestType: &vm.Type, UpstreamUuid: &id,
		Name: vm.Name, IsTemplate: new(false), ObservedPoolID: &vm.Pool, ObservationStatus: new("present"),
		CpuCount: new(int32(1)), MemoryMb: new(int32(1024)), DiskGb: new(4.0), Notes: new("old"),
	}
	obs := guestObservation{VM: vm, summary: &proxmox.VMConfigSummary{
		UpstreamUUID: id, Name: vm.Name, CPUCount: 4, MemoryMB: 2048, DiskGB: new(8.0), Notes: "new",
	}}
	plan := func(t *testing.T, obs guestObservation, row database.GetAllInventoryItemsRow) SyncChange {
		t.Helper()
		diff, err := computeSyncDiff([]guestObservation{obs}, []database.GetAllInventoryItemsRow{row}, nil)
		if err != nil || len(diff.Updates) != 1 || len(diff.Removes) != 0 || len(diff.Adds) != 0 {
			t.Fatalf("unexpected diff %+v (%v)", diff, err)
		}
		return diff.Updates[0]
	}
	change := plan(t, obs, row)
	if !change.Actionable || len(change.Fields) != 4 || change.ItemID != row.ID {
		t.Fatalf("config drift: %+v", change)
	}
	row.UpstreamUuid = new(uuid.New())
	if c := plan(t, obs, row); c.Actionable || c.observationStatus != "conflict" {
		t.Fatalf("changed identity: %+v", c)
	}
	obs.Type = "lxc"
	row.GuestType = new("lxc")
	row.UpstreamUuid = &id
	for _, status := range []string{"missing", "conflict"} {
		row.ObservationStatus = &status
		if c := plan(t, obs, row); c.Actionable || c.observationStatus != "conflict" {
			t.Fatalf("reappeared container: %+v", c)
		}
	}
	obs.err = errors.New("upstream unavailable")
	row.ObservationStatus = new("present")
	if c := plan(t, obs, row); c.Actionable || c.observationStatus == "conflict" {
		t.Fatalf("transient config failure: %+v", c)
	}
}
