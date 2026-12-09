package pods

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPodOperationRecoveryDatabase(t *testing.T) {
	url := os.Getenv("KAMINO_SYNC_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set KAMINO_SYNC_TEST_DATABASE_URL to a disposable database with schema.sql applied")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := database.New(db)
	folder := uuid.New()
	id, err := q.BeginPodOperation(ctx, database.BeginPodOperationParams{Kind: "Clone", Scope: folder.String(), FolderID: &folder})
	if err != nil {
		t.Fatal(err)
	}
	defer q.EndPodOperation(ctx, id)
	expected := uuid.New()
	const vmid = int32(499001)
	member := database.RecordPodOperationVMParams{OperationID: id, ExpectedUuid: expected, SourceItemID: uuid.New(), Action: "clone", Node: "node1", GuestType: "qemu", Vmid: vmid, Name: "student-vm"}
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
		case strings.HasSuffix(r.URL.Path, "/config"):
			data = map[string]any{"smbios1": "uuid=" + uuid.NewString()}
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
