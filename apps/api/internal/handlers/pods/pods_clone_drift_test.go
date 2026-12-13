package pods

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/google/uuid"
)

func TestCloneTracksGuestEditsAndRetainsMissingMember(t *testing.T) {
	db := handlertest.NewTestDatabase(t, "../../../database/schema/schema.sql")
	ctx := podTestUserContext(t)
	q := database.New(db)
	folder, pod, source, member, clone := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	identity := uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO resource_references(id,kind,pool_path,name) VALUES ($1,'folder','Lab','Lab'), ($2,'vm','Lab','member'), ($3,'vm','Templates','source')", folder, member, source)
	exec("INSERT INTO guest_identities(inventory_item_id,node,guest_type,vmid,upstream_uuid) VALUES ($1,'old-node','qemu',101,$2)", member, identity)
	exec("INSERT INTO pod_clone_targets(key,label,network_profile_key,lan_vnet,wan_bridge,wan_subnet,network_min,network_max,cloud_init_storage) VALUES ('lab','Lab','lan-router-v1','lan','wan','10.1.0.0/16',1,10,'local')")
	exec("INSERT INTO published_pods(id,title,slug,description,image_url,source_folder_id,publisher_principal_id,network_profile_key,clone_target_key) SELECT $1,'Pod','pod','Class','image',$2,id,'lan-router-v1','lab' FROM principals WHERE reserved_key='all-users'", pod, folder)
	exec("INSERT INTO published_pod_vms(pod_id,source_inventory_item_id,name,segment_key,sort_order) VALUES ($1,$2,'vm','lan',0)", pod, source)
	var owner uuid.UUID
	if err := db.QueryRow(ctx, "SELECT id FROM principals WHERE reserved_key='all-users'").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	_, err := q.InsertClonedPod(ctx, database.InsertClonedPodParams{
		ID: clone, PodID: pod, UserPrincipalID: owner, FolderID: folder,
		NetworkProfileKey: "lan-router-v1", CloneTargetKey: "lab", MinNetworkNumber: 1, MaxNetworkNumber: 10, AllocationBatchSize: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	var linked uuid.UUID
	if err := db.QueryRow(ctx, "SELECT cloned_pod_id FROM pod_network_allocations WHERE folder_id=$1", folder).Scan(&linked); err != nil || linked != clone {
		t.Fatalf("clone reservation owner = %v, %v", linked, err)
	}
	exec("INSERT INTO cloned_pod_vms(cloned_pod_id,inventory_item_id,published_pod_vm_id,sort_order) SELECT $1,$2,id,0 FROM published_pod_vms WHERE pod_id=$3", clone, member, pod)

	var live atomic.Pointer[proxmox.VM]
	var replaced, hidden atomic.Bool
	var identityReads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Cookie") != "PVEAuthCookie=test-ticket" {
			t.Errorf("unexpected provider mutation or credentials on %s %s", r.Method, r.URL)
		}
		var data any
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			guests := []proxmox.VM{}
			if vm := live.Load(); vm != nil && !hidden.Load() {
				guests = append(guests, *vm)
			}
			data = guests
		case "/api2/json/access/permissions":
			data = map[string]map[string]int{}
		case "/api2/json/pools":
			data = []proxmox.Pool{{PoolID: "Lab"}}
		case "/api2/json/nodes/node1/qemu/101/config":
			identityReads.Add(1)
			id := identity
			if replaced.Load() {
				id = uuid.New()
			}
			data = map[string]any{"smbios1": "uuid=" + id.String()}
		case "/api2/json/cluster/nextid":
			if vm := live.Load(); vm != nil {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]any{"errors": map[string]string{"vmid": "already exists"}})
				return
			}
			data = 101
		default:
			t.Errorf("unexpected lookup %s", r.URL)
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()
	px := proxmox.NewHTTPTestClient(server)
	resources := proxmoxinventory.New(px, db)
	h := PodsHandler{DB: db, PX: px, Authz: authorization.NewService(db, nil, resources, nil), Service: inventory.NewService(db, nil, resources)}
	check := func(wantCount int, wantStatus string) {
		t.Helper()
		resources.Invalidate()
		before := identityReads.Load()
		rows, status, err := h.hydrateClonedPodVMs(ctx, q, clone)
		if err != nil || len(rows) != wantCount || status != wantStatus {
			t.Fatalf("detail = %+v (%s), error %v", rows, status, err)
		}
		if wantCount == 1 && (rows[0].Name != "renamed" || *rows[0].CPUCount != 8 || *rows[0].MemoryMB != 4096 || *rows[0].DiskGB != 32) {
			t.Fatalf("stale guest details: %+v", rows[0])
		}
		summary, err := h.cloneRuntimeByID(ctx, q, []uuid.UUID{clone})
		if err != nil || summary[clone].vmCount != int32(wantCount) || summary[clone].status != wantStatus || identityReads.Load()-before > 1 {
			t.Fatalf("summary = %+v, error %v, identity reads %d", summary, err, identityReads.Load()-before)
		}
	}
	vm := proxmox.VM{VMID: 101, Name: "renamed", Pool: "Lab", Node: "node1", Status: "running", Type: "qemu", MaxCPU: 8, MaxMem: 4 << 30, MaxDisk: 32 << 30}
	live.Store(&vm)
	check(1, "running")
	replaced.Store(true)
	check(0, "unavailable")
	if err := h.deletePodVMByInventory(ctx, member, "member"); err == nil {
		t.Fatal("reused VMID was eligible for cleanup")
	}
	replaced.Store(false)
	moved := vm
	moved.Pool = "Other"
	live.Store(&moved)
	check(0, "unavailable")
	if err := h.deletePodVMByInventory(ctx, member, "member"); err == nil {
		t.Fatal("guest moved outside the expected pool was eligible for cleanup")
	}
	hidden.Store(true)
	check(0, "unavailable")
	if err := h.deletePodVMByInventory(ctx, member, "member"); err == nil {
		t.Fatal("a hidden guest was treated as deleted")
	}
	live.Store(nil)
	check(0, "unavailable")
	if err := h.deletePodVMByInventory(ctx, member, "member"); err != nil {
		t.Fatalf("externally deleted guest blocked cleanup: %v", err)
	}
	exec("DELETE FROM resource_references WHERE id=$1", member)
	rows, err := q.ListClonedPodVMs(ctx, []uuid.UUID{clone})
	if err != nil || len(rows) != 1 || rows[0].InventoryItemID != nil {
		t.Fatalf("expected member slot after deletion, got %+v (%v)", rows, err)
	}
	check(0, "unavailable")
}

func TestPersonalPodKeepsNetworkWhenRouterReferenceIsDeleted(t *testing.T) {
	db := handlertest.NewTestDatabase(t, "../../../database/schema/schema.sql")
	ctx := podTestUserContext(t)
	q := database.New(db)
	folder, router, owner, pod := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := db.Exec(ctx, "INSERT INTO resource_references(id,kind,pool_path,name) VALUES ($1,'folder','Personal','Personal'), ($2,'vm','Personal','Router')", folder, router); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO principals(id,principal_type,external_id) VALUES ($1,'user','student@ad')", owner); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO pod_clone_targets(key,label,network_profile_key,lan_vnet,wan_bridge,wan_subnet,network_min,network_max,cloud_init_storage) VALUES ('lab','Lab','lan-router-v1','lan','wan','10.1.0.0/16',1,10,'local')"); err != nil {
		t.Fatal(err)
	}
	created, err := q.InsertPersonalPod(ctx, database.InsertPersonalPodParams{
		ID: pod, UserPrincipalID: owner, FolderID: folder, CloneTargetKey: "lab", MinNetworkNumber: 1, MaxNetworkNumber: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := q.SetPersonalPodRouterInventoryItem(ctx, database.SetPersonalPodRouterInventoryItemParams{InventoryItemID: router, PersonalPodID: pod})
	if err != nil || updated != 1 {
		t.Fatalf("link router: %d, %v", updated, err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM resource_references WHERE id=$1", router); err != nil {
		t.Fatal(err)
	}
	record, err := q.GetPersonalPodByUser(ctx, owner)
	if err != nil || record.ID != pod || record.FolderID != folder || record.PersonalRouterID != nil || record.NetworkNumber != created.NetworkNumber {
		t.Fatalf("personal pod after router deletion: %+v, %v", record, err)
	}
	var reserved bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pod_network_unavailable_numbers WHERE clone_target_key='lab' AND network_number=$1)", created.NetworkNumber).Scan(&reserved); err != nil || !reserved {
		t.Fatalf("network number still reserved: %v, %v", reserved, err)
	}
}
