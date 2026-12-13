package pods

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"

	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestPodOperationRecoveryDatabase(t *testing.T) {
	ctx := proxmox.WithServiceCredentials(t.Context())
	db := handlertest.NewTestDatabase(t, "../../../database/schema/schema.sql")
	q := database.New(db)
	folder := uuid.New()
	id, err := q.BeginPodOperation(ctx, database.BeginPodOperationParams{Kind: "Clone", Scope: folder.String(), FolderID: &folder})
	if err != nil {
		t.Fatal(err)
	}
	defer q.EndPodOperation(ctx, id)
	expected := uuid.New()
	const vmid = int32(499001)
	member := database.RecordPodOperationVMParams{OperationID: id, ExpectedUuid: expected, SourceItemID: uuid.New(), Action: "clone", Node: "former-node", GuestType: "qemu", Vmid: vmid, Name: "student-vm"}
	if err := q.RecordPodOperationVM(ctx, member); err != nil {
		t.Fatal(err)
	}
	task := database.RecordPodOperationTaskParams{OperationID: id, Vmid: vmid, TaskKind: "Clone", TaskNode: "node1", TaskUpid: "task-101"}
	if err := q.RecordPodOperationTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if n, err := q.CompletePodOperationReview(ctx, id); err != nil || n != 0 {
		t.Fatalf("running operation could be released: %d, %v", n, err)
	}
	var restored, deleted atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("recovery mutated upstream with %s", r.Method)
			w.WriteHeader(405)
			return
		}
		var data any
		switch {
		case strings.Contains(r.URL.Path, "/tasks/"):
			data = map[string]any{"status": "stopped", "exitstatus": "OK"}
		case r.URL.Path == "/api2/json/cluster/resources":
			list := []proxmox.VM{}
			if !deleted.Load() {
				list = append(list, proxmox.VM{VMID: int(vmid), Type: "qemu", Node: "node1"})
			}
			data = list
		case r.URL.Path == "/api2/json/cluster/nextid":
			data = vmid
		case r.URL.Path == "/api2/json/nodes/node1/qemu/499001/config":
			identity := expected
			if !restored.Load() {
				identity = uuid.New()
			}
			data = map[string]any{"smbios1": "uuid=" + identity.String()}
		default:
			t.Errorf("unexpected recovery call %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()
	h := &PodsHandler{DB: db, PX: proxmox.NewHTTPTestClient(server)}
	if err := h.RecoverPodOperations(ctx); err != nil {
		t.Fatal(err)
	}
	vms, err := q.ListPodOperationVMs(ctx, id)
	if err != nil || len(vms) != 1 || !strings.Contains(vms[0].Observation, "identity differs") {
		t.Fatalf("recovered VMs = %+v, %v", vms, err)
	}
	restored.Store(true)
	for _, observation := range []string{"expected VM present on node1", "VM absent from cluster"} {
		rows, err := h.loadPodReviews(ctx)
		if err != nil || len(rows) != 1 || len(rows[0].VMs) != 1 || !strings.Contains(rows[0].VMs[0].Observation, observation) {
			t.Fatalf("wanted %q, got %+v, %v", observation, rows, err)
		}
		deleted.Store(true)
	}
	next := database.BeginPodOperationParams{Kind: "Clone", Scope: folder.String()}
	if _, err := q.BeginPodOperation(ctx, next); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("scope admitted a duplicate: %v", err)
	}
	ids, err := q.ListReservedProxmoxVMIDs(ctx)
	if err != nil || !slices.Contains(ids, vmid) {
		t.Fatalf("unfinished VMID lost its reservation: %v", err)
	}
	if n, err := q.CompletePodOperationReview(ctx, id); err != nil || n != 1 {
		t.Fatalf("review completion = %d, %v", n, err)
	}
	newID, err := q.BeginPodOperation(ctx, next)
	if err != nil {
		t.Fatalf("scope stayed blocked after reviewed resolution: %v", err)
	}
	defer q.EndPodOperation(ctx, newID)
}
