package pods

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/principals/proxmoxprincipals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/MaxwellCaron/kamino/internal/vmactions"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestRealmRevocationRemovesPodAndManagementAccess(t *testing.T) {
	db := handlertest.NewTestDatabase(t, "../../../database/schema/schema.sql")
	q := database.New(db)
	ctx := podTestUserContext(t)
	user, group, folder, pod, clone := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	setup := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	setup("INSERT INTO principals(id,principal_type,external_id) VALUES ($1,'user','student@ad'),($2,'group','class')", user, group)
	setup("INSERT INTO management_permission_grants(group_principal_id,permission_key) VALUES ($1,'manager')", group)
	setup("INSERT INTO resource_references(id,name,kind,pool_path) VALUES ($1,'Catalog','folder','Catalog')", folder)
	setup("INSERT INTO pod_clone_targets(key,label,network_profile_key,lan_vnet,wan_bridge,wan_subnet,network_min,network_max,cloud_init_storage) VALUES ('labs','Labs','lan-router-v1','lan','vmbr0','10.1.0.0/16',1,254,'local')")
	setup("INSERT INTO published_pods(id,title,slug,description,image_url,source_folder_id,publisher_principal_id,network_profile_key,clone_target_key) VALUES ($1,'Class','class','Class pod','image',$2,$3,'lan-router-v1','labs')", pod, folder, user)
	setup("INSERT INTO published_pod_principals(pod_id,principal_id,sort_order,relation) VALUES ($1,$2,0,'audience')", pod, group)
	setup("INSERT INTO cloned_pods(id,pod_id,user_principal_id,folder_id,network_number,network_profile_key,clone_target_key) VALUES ($1,$2,$3,$4,1,'lan-router-v1','labs')", clone, pod, group, folder)
	templateUUID := uuid.New()
	template := proxmoxinventory.ResourceID("/vms/101")
	setup("INSERT INTO resource_references(id,pool_path,name,kind) VALUES ($1,'Catalog','workstation','vm')", template)
	setup("INSERT INTO guest_identities(inventory_item_id,node,vmid,upstream_uuid,guest_type) VALUES ($1,'old-node',101,$2,'qemu')", template, templateUUID)
	setup("INSERT INTO published_pod_vms(pod_id,source_inventory_item_id,name,segment_key,sort_order) VALUES ($1,$2,'workstation','lan',0)", pod, template)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	var member atomic.Bool
	member.Store(true)
	var calls, templateFlag atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/nodes/node1/qemu/101/config":
			id := templateUUID
			if templateFlag.Load() == 2 {
				id = uuid.New()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"smbios1": "uuid=" + id.String(), "template": 1}})
			return
		case "/api2/json/pools":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []proxmox.Pool{}})
			return
		case "/api2/json/access/permissions":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{}})
			return
		case "/api2/json/cluster/resources":
			guests := []proxmox.VM{}
			if flag := templateFlag.Load(); flag >= 0 {
				guests = append(guests, proxmox.VM{Node: "node1", VMID: 101, Type: "qemu", Template: min(int(flag), 1), MaxCPU: 4, MaxMem: 8 << 30, MaxDisk: 24 << 30})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": guests})
			return
		}
		if r.URL.RequestURI() != "/api2/json/access/users?full=1" || r.Header.Get("Cookie") != "PVEAuthCookie=test-ticket" {
			t.Errorf("unexpected Proxmox request %s", r.URL)
		}
		calls.Add(1)
		user := proxmox.AccessUser{UserID: "student@ad", Enable: 1}
		if member.Load() {
			user.Groups = "class,uncached-group"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []proxmox.AccessUser{user}})
	}))
	defer upstream.Close()
	px := proxmox.NewHTTPTestClient(upstream)
	directory := proxmoxprincipals.NewService(db, px)
	authz := authorization.NewService(db, nil, proxmoxinventory.New(px, db), directory.Membership)
	claims := vmactions.NewPodCloneClaims(db, directory.CloneOwnerIDs)
	h := PodsHandler{DB: db, Authz: authz}
	for _, wantMember := range []bool{true, false} {
		member.Store(wantMember)
		ctx := authorization.WithPrincipalCache(ctx)
		before := calls.Load()
		manager, err := authz.IsManager(ctx, user)
		if err != nil || manager != wantMember {
			t.Fatalf("manager = %t, %v; member = %t", manager, err, wantMember)
		}
		membership, err := authz.Membership(ctx, user)
		if err != nil || wantMember && membership.GroupCount != 2 || !wantMember && membership.GroupCount != 0 {
			t.Fatalf("realm group count = %d, %v", membership.GroupCount, err)
		}
		ids, reqErr := h.podSubjects(ctx, user)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		pods, err := q.ListVisiblePublishedPodsForPrincipal(ctx, ids)
		if err != nil || (len(pods) == 1) != wantMember {
			t.Fatalf("catalog = %v, %v; member = %t", pods, err, wantMember)
		}
		_, accessErr := h.loadAccessibleClonedPod(ctx, q, user, clone)
		if (accessErr == nil) != wantMember || (!wantMember && accessErr.Status != http.StatusNotFound) {
			t.Fatalf("clone error = %v; member = %t", accessErr, wantMember)
		}
		_, err = q.GetVisiblePublishedPodBySlug(ctx, database.GetVisiblePublishedPodBySlugParams{Slug: "class", SubjectIds: ids})
		if wantMember && err != nil || !wantMember && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("catalog detail error = %v; member = %t", err, wantMember)
		}
		if calls.Load() != before+1 {
			t.Fatal("pod and control-plane checks did not share the request's realm snapshot")
		}
		err = claims.Claim(ctx, pod, user, "clone", user)
		if wantMember && !errors.Is(err, vmactions.ErrPodAlreadyCloned) || !wantMember && err != nil {
			t.Fatalf("overlapping group clone claim = %v; member = %t", err, wantMember)
		}
		if err == nil {
			if err := claims.Release(ctx, pod, user); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, state := range []int32{1, 0, -1, 2, 1} {
		templateFlag.Store(state)
		authz.Resources.Invalidate()
		unavailable, templates, err := h.publishedTemplates(ctx, q, []uuid.UUID{pod})
		if err != nil || unavailable[pod] != (state != 1) {
			t.Fatalf("live template flag %d: unavailable = %v, %v", state, unavailable, err)
		}
		vm := publishedVMFromRow(database.ListPublishedPodVMsByPodIDsRow{}, templates[template])
		if state == 1 {
			if vm.CPUCount == nil || *vm.CPUCount != 4 || vm.MemoryGB == nil || *vm.MemoryGB != 8 || vm.StorageGB == nil || *vm.StorageGB != 24 {
				t.Fatalf("unexpected template hardware: %+v", vm)
			}
		} else if vm.CPUCount != nil || vm.MemoryGB != nil || vm.StorageGB != nil {
			t.Fatalf("unavailable template exposed hardware: %+v", vm)
		}
	}
}
