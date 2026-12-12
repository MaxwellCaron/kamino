package proxmoxsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// KAMINO_SYNC_TEST_DATABASE_URL must point to a disposable database with schema.sql applied.
func TestInventoryImportDatabase(t *testing.T) {
	url := os.Getenv("KAMINO_SYNC_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set KAMINO_SYNC_TEST_DATABASE_URL to an isolated test database")
	}
	ctx := proxmox.WithServiceCredentials(t.Context())
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 1 // Exercise transaction-local quota bypass on a reused connection.
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := database.New(db)
	root, err := q.CreateRootFolder(ctx, "Sync_test_"+strings.ReplaceAll(uuid.NewString(), "-", ""))
	if err != nil {
		t.Fatal(err)
	}
	defer q.DeleteInventoryItem(ctx, root)
	if err := q.UpdateInventoryFolderVMLimit(ctx, database.UpdateInventoryFolderVMLimitParams{ID: root, VmLimit: new(int32(1))}); err != nil {
		t.Fatal(err)
	}
	importer := NewInventoryImporter(db, nil)
	sharedUUID := uuid.New()
	template := &proxmox.VMConfigSummary{Name: "template", UpstreamUUID: sharedUUID, IsTemplate: true, DiskGB: new(float64(8))}
	clone := &proxmox.VMConfigSummary{Name: "clone", UpstreamUUID: sharedUUID, DiskGB: new(float64(8))}
	persist := func(node string, id int, s *proxmox.VMConfigSummary) {
		t.Helper()
		if err := persistGuest(importer, ctx, root, node, id, s, scanGuest); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id int) database.GetProxmoxVMByIdentityRow {
		t.Helper()
		r, err := q.GetProxmoxVMByIdentity(ctx, database.GetProxmoxVMByIdentityParams{UpstreamUuid: sharedUUID, Vmid: int32(id)})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	persist("node1", 800001, template)
	original := get(800001)
	var aclID uuid.UUID
	err = db.QueryRow(ctx, `INSERT INTO inventory_acl_entries (inventory_item_id,principal_id,effect,permissions) SELECT $1,id,'allow',1 FROM principals WHERE provider_id IN (SELECT id FROM principal_providers WHERE provider_type='system') LIMIT 1 RETURNING id`, original.InventoryItemID).Scan(&aclID)
	if err != nil {
		t.Fatal(err)
	}
	persist("node1", 800002, clone)
	cloneID := get(800002).InventoryItemID
	if cloneID == original.InventoryItemID {
		t.Fatal("template and clone share an inventory item")
	}
	for range 3 {
		persist("node1", 800001, template)
		persist("node1", 800002, clone)
	}
	if get(800001).InventoryItemID != original.InventoryItemID || get(800002).InventoryItemID != cloneID {
		t.Fatal("repeated sync changed inventory IDs")
	}
	var isTemplate bool
	if err := db.QueryRow(ctx, "SELECT is_template FROM proxmox_vms WHERE inventory_item_id=$1", original.InventoryItemID).Scan(&isTemplate); err != nil || !isTemplate {
		t.Fatalf("template flag changed: %v", err)
	}
	// A node migration updates the locator while preserving references and unknown disk metadata.
	template.Name = "renamed"
	template.DiskGB = nil
	persist("node2", 800001, template)
	migrated := get(800001)
	if migrated.InventoryItemID != original.InventoryItemID || migrated.Node != "node2" || migrated.Name != "renamed" || migrated.DiskGb == nil || *migrated.DiskGb != 8 {
		t.Fatalf("migration lost metadata: %+v", migrated)
	}
	var aclItem uuid.UUID
	if err := db.QueryRow(ctx, "SELECT inventory_item_id FROM inventory_acl_entries WHERE id=$1", aclID).Scan(&aclItem); err != nil || aclItem != original.InventoryItemID {
		t.Fatalf("ACL reference lost: %v", err)
	}
	// Reused locators must never delete old inventory or transfer its ACLs.
	replacement := *template
	replacement.UpstreamUUID = uuid.New()
	if err := persistGuest(importer, ctx, root, "node2", 800001, &replacement, scanGuest); err == nil || !strings.Contains(err.Error(), "preserved") {
		t.Fatalf("expected identity conflict, got %v", err)
	}
	if get(800001).InventoryItemID != original.InventoryItemID {
		t.Fatal("conflict replaced existing item")
	}
	// Failed or committed import transactions must not disable normal provisioning quotas.
	_, err = q.CreateVMItem(ctx, database.CreateVMItemParams{ParentID: &root, Name: "over-quota"})
	if err == nil || !strings.Contains(err.Error(), "Folder limit exceeded") {
		t.Fatalf("ordinary quota bypassed: %v", err)
	}
	if err := persistGuest(importer, ctx, root, "node1", 800003, clone, provisionGuest); err == nil {
		t.Fatal("provisioning bypassed quota")
	}
	// A failed import must suppress selected removals and leave existing data intact.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "node offline", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	importer.client = proxmox.NewHTTPTestClient(server)
	results := importer.applySyncDiff(ctx, SyncDiff{
		Adds:    []SyncChange{{ID: "node1/800004", Kind: SyncChangeAdd, Node: "node1", VMID: 800004, GuestType: "qemu", Actionable: true}},
		Removes: []SyncChange{{ID: "node1/800002", Kind: SyncChangeRemove, ItemID: cloneID, Actionable: true}},
	}, SyncSelection{AddIDs: []string{"node1/800004"}, RemoveIDs: []string{"node1/800002"}})
	if len(results) != 2 || results[0].Status != "error" || results[1].Status != "skipped" {
		t.Fatalf("unexpected results: %+v", results)
	}
	if get(800002).InventoryItemID != cloneID {
		t.Fatal("failed import removed existing item")
	}
	// A stale removal from the pre-migration diff must not delete the moved item.
	stale := importer.applyRemove(ctx, q, SyncChange{ID: "node1/800001", Node: "node1", VMID: 800001, ItemID: original.InventoryItemID}, time.Now())
	if stale.Status != "skipped" {
		t.Fatalf("stale migration removal: %+v", stale)
	}
	// An unavailable node is not evidence that an existing VM was deleted.
	offline := importer.applyRemove(ctx, q, SyncChange{ID: "node1/800002", Node: "node1", VMID: 800002, ItemID: cloneID}, time.Now())
	if offline.Status != "skipped" {
		t.Fatalf("offline removal: %+v", offline)
	}
	if get(800002).InventoryItemID != cloneID {
		t.Fatal("offline node removed existing inventory")
	}

	// Diskless guests can be imported through the read-only HTTP path.
	disklessServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected Proxmox write: %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if err := json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"smbios1": "uuid=" + sharedUUID.String()}}); err != nil {
			t.Fatalf("encode API response: %v", err)
		}
	}))
	defer disklessServer.Close()
	importer.client = proxmox.NewHTTPTestClient(disklessServer)
	if err := observeGuest(importer, ctx, root, "node1", 800005); err != nil {
		t.Fatal(err)
	}
	diskless := get(800005)
	if diskless.DiskGb == nil || *diskless.DiskGb != 0 {
		t.Fatalf("diskless guest was not imported: %+v", diskless)
	}

	// Observing a different provider pool must not change the app's inventory parent.
	other, err := q.CreateChildFolder(ctx, database.CreateChildFolderParams{ParentID: &root, Name: "local"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = importer.persistObservation(ctx, guestObservation{VM: proxmox.VM{Node: "node2", VMID: 800001, Type: "qemu", Pool: "operator"}, summary: template}, other, original.InventoryItemID, time.Now(), scanGuest)
	if err != nil {
		t.Fatal(err)
	}
	reloaded := get(800001)
	if reloaded.ParentID == nil || *reloaded.ParentID != root {
		t.Fatal("provider observation moved the ACL parent")
	}
	rows, err := q.GetAllInventoryItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := computeFixtureDiff([]proxmox.VM{
		{Node: "node2", VMID: 800001, Name: "renamed", Type: "qemu", Template: 1, Pool: "operator"},
		{Node: "node1", VMID: 800002, Name: "clone", Type: "qemu"},
		{Node: "node1", VMID: 800005, Name: "VM 800005", Type: "qemu"},
	}, rows, func(uuid.UUID) ([]string, error) { return nil, nil })
	if err != nil || len(diff.Adds)+len(diff.Updates)+len(diff.Removes) != 0 {
		t.Fatalf("sync did not converge: %+v, %v", diff, err)
	}
	absentServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api2/json/cluster/nextid" {
			id := r.URL.Query().Get("vmid")
			if id == "800001" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errors":{"vmid":"VMID already exists"}}`))
			} else {
				_ = json.NewEncoder(w).Encode(map[string]string{"data": id})
			}
			return
		}
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer absentServer.Close()
	importer.client = proxmox.NewHTTPTestClient(absentServer)
	// A positively absent guest with Kamino policy is retained with its last successful observation.
	kept := importer.applyRemove(ctx, q, SyncChange{ID: "node2/800001", Kind: SyncChangeRemove, Node: "node2", VMID: 800001, ItemID: original.InventoryItemID}, time.Now())
	if kept.Status != "skipped" {
		t.Fatalf("expected preservation: %+v", kept)
	}
	// 800001 is still present in the cluster listing. Its ACLs and status must survive the old locator returning 404.
	originalRow, err := q.GetProxmoxVMByInventoryItemID(ctx, original.InventoryItemID)
	if err != nil || originalRow.ObservationStatus != "present" {
		t.Fatalf("lost present binding: %+v %v", originalRow, err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO inventory_acl_entries(inventory_item_id,principal_id,effect,permissions) SELECT $1,principal_id,'allow',1 FROM inventory_acl_entries WHERE id=$2", cloneID, aclID); err != nil {
		t.Fatal(err)
	}
	kept = importer.applyRemove(ctx, q, SyncChange{ID: "node1/800002", Kind: SyncChangeRemove, Node: "node1", VMID: 800002, ItemID: cloneID}, time.Now())
	keptRow, err := q.GetProxmoxVMByInventoryItemID(ctx, cloneID)
	if kept.Status != "skipped" || err != nil || keptRow.ObservationStatus != "missing" {
		t.Fatalf("missing ACL referent: %+v %+v %v", kept, keptRow, err)
	}
	removed := importer.applyRemove(ctx, q, SyncChange{ID: "node1/800005", Node: "node1", VMID: 800005, ItemID: diskless.InventoryItemID, Actionable: true}, time.Now())
	if removed.Status != "success" {
		t.Fatalf("confirmed absence was not reconciled: %+v", removed)
	}

	t.Run("bound-folder import and config-only refresh", func(t *testing.T) {
		if _, err := db.Exec(ctx, "UPDATE inventory_items SET proxmox_pool_id='bound-lab' WHERE id=$1", other); err != nil {
			t.Fatal(err)
		}
		guestID := uuid.New()
		var edited atomic.Bool
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Errorf("unexpected provider write: %s", r.Method)
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api2/json/cluster/resources":
				pool := "bound-lab"
				if edited.Load() {
					pool = "external-move"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []proxmox.VM{{VMID: 800006, Name: "observed", Node: "node1", Type: "qemu", Pool: pool}}})
			case "/api2/json/nodes/node1/qemu/800006/config":
				cores := 1
				if edited.Load() {
					cores = 4
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"name": "observed", "cores": cores, "smbios1": "uuid=" + guestID.String(), "memory": 2048}})
			default:
				http.NotFound(w, r)
			}
		}))
		defer upstream.Close()
		importer.client = proxmox.NewHTTPTestClient(upstream)
		apply := func(sel SyncSelection) {
			t.Helper()
			result, err := importer.ApplySync(ctx, sel)
			if err != nil || len(result) != 1 || result[0].Status != "success" {
				t.Fatalf("apply: %+v %v", result, err)
			}
		}
		apply(SyncSelection{AddIDs: []string{"node1/800006"}})
		edited.Store(true)
		apply(SyncSelection{UpdateIDs: []string{"node1/800006"}})
		item, err := q.GetProxmoxVMByIdentity(ctx, database.GetProxmoxVMByIdentityParams{UpstreamUuid: guestID, Vmid: 800006})
		if err != nil || item.ParentID == nil || *item.ParentID != other || item.CpuCount == nil || *item.CpuCount != 4 {
			t.Fatalf("projection lost local parent or config: %+v %v", item, err)
		}
		stored, err := q.GetProxmoxVMByInventoryItemID(ctx, item.InventoryItemID)
		if err != nil || stored.ObservedPoolID != "external-move" {
			t.Fatalf("pool readback: %+v %v", stored, err)
		}
		diff, err := importer.Plan(ctx)
		if err != nil || len(diff.Updates) != 0 || len(diff.Adds) != 0 {
			t.Fatalf("did not converge: %+v %v", diff, err)
		}
	})

}

func persistGuest(importer *InventoryImporter, ctx context.Context, root uuid.UUID, node string, id int, summary *proxmox.VMConfigSummary, purpose observationPurpose) error {
	_, err := importer.persistObservation(ctx, guestObservation{VM: proxmox.VM{Node: node, VMID: id, Type: "qemu"}, summary: summary}, root, uuid.Nil, time.Now(), purpose)
	return err
}

func observeGuest(importer *InventoryImporter, ctx context.Context, root uuid.UUID, node string, id int) error {
	obs := importer.readGuest(ctx, proxmox.VM{Node: node, VMID: id, Type: "qemu"})
	if obs.err != nil {
		return obs.err
	}
	_, err := importer.persistObservation(ctx, obs, root, uuid.Nil, time.Now(), scanGuest)
	return err
}
