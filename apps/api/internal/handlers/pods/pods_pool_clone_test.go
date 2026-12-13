package pods

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/MaxwellCaron/kamino/internal/vmidalloc"
	"github.com/google/uuid"
)

func podTestUserContext(t *testing.T) context.Context {
	t.Helper()
	return proxmox.WithUserTicket(t.Context(), "session", proxmox.TicketAuthResult{UserID: "student@ad", Ticket: "test-ticket", CSRF: "test-csrf", IssuedAt: time.Now()})
}

func TestPoolCloneCheckpointsDatabase(t *testing.T) {
	db := handlertest.NewTestDatabase(t, "../../../database/schema/schema.sql")
	q := database.New(db)
	ctx := podTestUserContext(t)
	var owner uuid.UUID
	if err := db.QueryRow(ctx, "INSERT INTO principals(principal_type,external_id) VALUES ('user','student@ad') RETURNING id").Scan(&owner); err != nil {
		t.Fatal(err)
	}

	const pool = "Labs/Student"
	const upid = "UPID:node1:clone-workload"
	const vmid = 401
	pools := []proxmox.Pool{{PoolID: "Labs"}}
	guests := []proxmox.VM{{VMID: 100, Name: "router-template", Node: "node1", Type: "qemu", Pool: "Labs", Template: 1}}
	templateUUID := uuid.New()
	smbios := "uuid=" + templateUUID.String()
	var aclWrites int
	var mu sync.Mutex
	var operation uuid.UUID
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Cookie") != "PVEAuthCookie=test-ticket" || r.Header.Get("Authorization") != "" {
			t.Error("provider call did not use caller ticket")
		}
		var data any
		switch {
		case r.URL.Path == "/api2/json/pools" && r.Method == http.MethodGet:
			data = pools
		case r.URL.Path == "/api2/json/pools" && r.Method == http.MethodPost:
			if got := r.FormValue("poolid"); got != pool {
				t.Errorf("created pool = %q", got)
			}
			var recorded string
			if err := db.QueryRow(ctx, "SELECT target_pool FROM pod_operations WHERE id=$1", operation).Scan(&recorded); err != nil || recorded != pool {
				t.Errorf("pool intent before submission = %q, %v", recorded, err)
			}
			pools = append(pools, proxmox.Pool{PoolID: pool})
		case r.URL.Path == "/api2/json/cluster/resources" && r.Method == http.MethodGet:
			data = guests
		case r.URL.Path == "/api2/json/access/permissions" && r.Method == http.MethodGet:
			data = map[string]map[string]int{"/": {"VM.Audit": 1, "VM.Clone": 1, "Pool.Allocate": 1}}
		case r.URL.Path == "/api2/json/nodes/node1/qemu/100/config" && r.Method == http.MethodGet:
			data = map[string]any{"name": "router-template", "template": 1, "smbios1": "uuid=" + templateUUID.String()}
		case r.URL.Path == "/api2/json/nodes/node1/qemu/100/clone" && r.Method == http.MethodPost:
			if r.FormValue("newid") != "401" || r.FormValue("pool") != pool {
				t.Errorf("unexpected clone placement: %v", r.Form)
			}
			guests = append(guests, proxmox.VM{VMID: vmid, Name: "Router", Node: "node1", Type: "qemu", Pool: pool})
			data = upid
		case r.URL.Path == "/api2/json/nodes/node1/tasks/"+upid+"/status" && r.Method == http.MethodGet:
			rows, err := q.ListPodOperationVMs(ctx, operation)
			if err != nil || len(rows) != 1 || rows[0].TaskUpid != upid {
				t.Errorf("first status poll lacked a durable UPID: %+v, %v", rows, err)
			}
			data = map[string]any{"status": "stopped", "exitstatus": "OK"}
		case r.URL.Path == "/api2/json/nodes/node1/qemu/401/config" && r.Method == http.MethodGet:
			data = map[string]any{"name": "Router", "smbios1": smbios, "cores": 1, "memory": 512}
		case r.URL.Path == "/api2/json/nodes/node1/qemu/401/config" && r.Method == http.MethodPut:
			smbios = r.FormValue("smbios1")
		case r.URL.Path == "/api2/json/access/acl" && r.Method == http.MethodPut:
			aclWrites++
			if r.FormValue("path") != "/vms/401" || r.FormValue("users") != "student@ad" || r.FormValue("roles") != "LabStudent" || r.FormValue("propagate") != "0" {
				t.Errorf("unexpected ACL assignment: %v", r.Form)
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	px := proxmox.NewHTTPTestClient(upstream)
	resources := proxmoxinventory.New(px, db)
	inv := inventory.NewService(db, nil, resources)
	authz := authorization.NewService(db, nil, resources, nil)
	templateID := proxmoxinventory.ResourceID("/vms/100")
	h := PodsHandler{DB: db, PX: px, Service: inv, Authz: authz, RouterTemplateItemID: templateID, Allocator: vmidalloc.New(px, q)}
	opCtx, reqErr := h.beginPodOperation(ctx, "Clone", "test-pool-owner", nil)
	if reqErr != nil {
		t.Fatal(reqErr)
	}
	operation = podOperationID(opCtx)
	target, reqErr := h.createOperationPool(opCtx, proxmoxinventory.ResourceID("/pool/Labs"), "Student")
	if reqErr != nil {
		t.Fatal(reqErr)
	}
	placement, err := inv.ResolveFolderPlacement(ctx, target)
	if err != nil || placement.PoolID != pool || placement.FolderID != proxmoxinventory.ResourceID("/pool/"+pool) {
		t.Fatalf("placement = %+v, %v", placement, err)
	}
	batch, err := h.Allocator.NewBatch(ctx, vmidalloc.Range{Min: vmid, Max: vmid}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer batch.Release()
	results, _, reqErr := h.clonePublishedPodVMs(opCtx, owner, placement, "node1", []database.ListPublishedPodVMsForCloneRow{{IsRouter: true, Name: "Router", RoleID: "LabStudent"}}, batch, nil)
	if reqErr != nil {
		t.Fatalf("%s: %v", reqErr.Operation, reqErr.Err)
	}
	if len(results) != 1 || results[0].clone.VMID != vmid || aclWrites != 1 {
		t.Fatalf("clone results = %+v, role assignments = %d", results, aclWrites)
	}
	source, err := q.GetProxmoxVMByInventoryItemID(ctx, templateID)
	if err != nil || source.UpstreamUuid != templateUUID {
		t.Fatalf("template identity = %+v, %v", source, err)
	}
	journal, err := q.ListPodOperationVMs(ctx, operation)
	if err != nil || len(journal) != 1 || journal[0].InventoryItemID == nil || *journal[0].InventoryItemID != results[0].clone.InventoryItemID || journal[0].SourceItemID != templateID {
		t.Fatalf("clone journal = %+v, %v", journal, err)
	}
	resources.Invalidate()
	item, err := resources.Resolve(ctx, results[0].clone.InventoryItemID)
	if err != nil || item.ParentID == nil || *item.ParentID != target || item.PoolID != pool {
		t.Fatalf("clone folder = %+v, %v", item, err)
	}

	external := uuid.New()
	err = q.EnsureGuestReference(ctx, database.EnsureGuestReferenceParams{
		ID: external, PoolPath: pool, Name: "external", Owned: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := inv.BuildFolderDeletionPlan(ctx, target)
	if err != nil || len(plan.ProxmoxVMs) != 1 || plan.ProxmoxVMs[0].InventoryItemID != item.ID ||
		len(plan.ProxmoxPools) != 1 || plan.ProxmoxPools[0] != pool {
		t.Fatalf("cleanup included an unrelated resource or lost the cloned guest: %+v, %v", plan, err)
	}
}
