package requestarchive

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

func TestArchivedTaskCutover(t *testing.T) {
	db := handlertest.NewTestDatabase(t, "../../database/schema/schema.sql")
	ctx := proxmox.WithServiceCredentials(t.Context())
	q := database.New(db)
	provider, err := q.CreatePrincipalProvider(ctx, database.CreatePrincipalProviderParams{ProviderType: database.PrincipalProviderTypeProxmox, Name: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	var requester uuid.UUID
	if err := db.QueryRow(ctx, "INSERT INTO principals(provider_id,principal_type,external_id) VALUES ($1,'user','owner@pve') RETURNING id", provider).Scan(&requester); err != nil {
		t.Fatal(err)
	}
	var observed atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api2/json/nodes/node1/tasks/UPID:accepted/status" {
			t.Errorf("unexpected provider call %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if observed.Add(1) == 1 {
			fmt.Fprint(w, `{"data":{"status":"running"}}`)
		} else {
			fmt.Fprint(w, `{"data":{"status":"stopped","exitstatus":"OK"}}`)
		}
	}))
	t.Cleanup(upstream.Close)
	service := archive{db, proxmox.NewHTTPTestClient(upstream), audit.NewService(db)}
	create := func(status string, node, upid any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := db.QueryRow(ctx, "INSERT INTO requests(family,kind,status,requester_principal_id,task_node,task_upid) VALUES ('inventory','inventory.vm.power',$1,$2,$3,$4) RETURNING id", status, requester, node, upid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	pending, unknown, running := create("pending", nil, nil), create("executing", nil, nil), create("executing", "node1", "UPID:accepted")
	check := func(id uuid.UUID, status string, eventCount int) {
		t.Helper()
		var recorded string
		var count int
		if err := db.QueryRow(ctx, "SELECT status, (SELECT count(*) FROM request_events WHERE request_id=requests.id) FROM requests WHERE id=$1", id).Scan(&recorded, &count); err != nil {
			t.Fatal(err)
		}
		if recorded != status || count != eventCount {
			t.Fatalf("request %s: got %s with %d events, want %s with %d", id, recorded, count, status, eventCount)
		}
	}
	for pass := 0; pass < 3; pass++ {
		retry, err := service.reconcile(ctx)
		if err != nil || retry != (pass == 0) {
			t.Fatalf("pass %d: retry %t, error %v", pass, retry, err)
		}
		check(pending, "pending", 0)
		check(unknown, "outcome_unconfirmed", 1)
		if pass == 0 {
			check(running, "outcome_unconfirmed", 1)
		} else {
			check(running, "executed", 2)
		}
	}
	if observed.Load() != 2 {
		t.Fatalf("expected 2 status reads, got %d", observed.Load())
	}
}
