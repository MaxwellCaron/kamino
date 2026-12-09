package requests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func recoveryTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("KAMINO_SYNC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set KAMINO_SYNC_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	schema := "request_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg := db.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sql, err := os.ReadFile("../../database/schema/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Only this test schema belongs to the fixture.
	schemaSQL := strings.Replace(string(sql), "ALTER DATABASE kamino SET timezone TO 'UTC';", "", 1)
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestRecoverRequestTasksDatabase(t *testing.T) {
	db := recoveryTestDB(t)
	ctx := context.Background()
	q := database.New(db)
	provider, err := q.CreatePrincipalProvider(ctx, database.CreatePrincipalProviderParams{ProviderType: database.PrincipalProviderTypeProxmox, Name: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	principal := func(name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := db.QueryRow(ctx, "INSERT INTO principals (provider_id,principal_type,external_id,name) VALUES ($1,'user',$2,$2) RETURNING id", provider, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	requester, reviewer := principal("requester"), principal("reviewer")
	root, err := q.CreateRootFolder(ctx, "Recovery")
	if err != nil {
		t.Fatal(err)
	}
	item, err := q.CreateVMItem(ctx, database.CreateVMItemParams{ParentID: &root, Name: "test-vm"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		checkpoint bool
		firstBody  string
		httpCode   int
		want       database.RequestStatus
	}{
		{"completed", true, `{"data":{"status":"stopped","exitstatus":"OK"}}`, 200, database.RequestStatusExecuted},
		{"terminal failure", true, `{"data":{"status":"stopped","exitstatus":"disk error"}}`, 200, database.RequestStatusExecutionFailed},
		{"missing task record", false, "", 0, database.RequestStatusOutcomeUnconfirmed},
		{"task status unavailable", true, "", 502, database.RequestStatusOutcomeUnconfirmed},
		{"task still running", true, `{"data":{"status":"running"}}`, 200, database.RequestStatusOutcomeUnconfirmed},
		{"exit status missing", true, `{"data":{"status":"stopped"}}`, 200, database.RequestStatusOutcomeUnconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created, err := q.CreateRequest(ctx, database.CreateRequestParams{Family: database.RequestFamilyInventory, Kind: RequestKindInventoryVMPower, RequesterPrincipalID: requester})
			if err != nil {
				t.Fatal(err)
			}
			id := created.ID
			if _, err := q.CreateInventoryRequest(ctx, database.CreateInventoryRequestParams{RequestID: id, InventoryItemID: item, PowerAction: validPowerAction(database.InventoryRequestPowerActionPowerOn)}); err != nil {
				t.Fatal(err)
			}
			approved, err := q.ApproveRequest(ctx, database.ApproveRequestParams{ID: id, ReviewerPrincipalID: &reviewer})
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range []database.CreateRequestEventParams{
				{RequestID: id, EventKind: database.RequestEventKindSubmitted, ActorPrincipalID: &requester, ToStatus: database.RequestStatusPending},
				{RequestID: id, EventKind: database.RequestEventKindApproved, ActorPrincipalID: &reviewer, FromStatus: validRequestStatus(database.RequestStatusPending), ToStatus: database.RequestStatusApproved},
				{RequestID: id, EventKind: database.RequestEventKindExecutionStarted, ActorPrincipalID: &reviewer, FromStatus: validRequestStatus(database.RequestStatusApproved), ToStatus: database.RequestStatusExecuting},
			} {
				if _, err := q.CreateRequestEvent(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			before, err := q.ListRequestEventsByRequestID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			task := proxmox.Task{Node: "node1", UPID: "UPID:node1:" + id.String()}
			if tc.checkpoint {
				if _, err := q.RecordRequestTask(ctx, database.RecordRequestTaskParams{ID: id, TaskNode: &task.Node, TaskUpid: &task.UPID}); err != nil {
					t.Fatal(err)
				}
			}
			var polls atomic.Int32
			var finish atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api2/json/nodes/node1/tasks/"+task.UPID+"/status" {
					t.Errorf("unexpected upstream request during recovery: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				polls.Add(1)
				if finish.Load() {
					fmt.Fprint(w, `{"data":{"status":"stopped","exitstatus":"OK"}}`)
					return
				}
				w.WriteHeader(tc.httpCode)
				fmt.Fprint(w, tc.firstBody)
			}))
			t.Cleanup(upstream.Close)
			svc := &Service{db: db, px: proxmox.NewHTTPTestClient(upstream), audit: audit.NewService(db)}
			svc.activeExecutions.Store(id, struct{}{})
			if _, err := svc.RecoverInterruptedRequests(ctx); err != nil {
				t.Fatal(err)
			}
			if polls.Load() != 0 {
				t.Fatal("recovery polled a live execution")
			}
			if row, err := q.GetRequestByID(ctx, id); err != nil || row.Status != database.RequestStatusExecuting {
				t.Fatalf("live execution changed: %v, %v", row.Status, err)
			}
			svc.activeExecutions.Delete(id)
			assertState := func(want database.RequestStatus, outcomeEvents int) {
				t.Helper()
				row, err := q.GetRequestByID(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if row.Status != want || row.ReviewerPrincipalID == nil || *row.ReviewerPrincipalID != reviewer || !row.ReviewedAt.Time.Equal(approved.ReviewedAt.Time) {
					t.Fatalf("recovered status/reviewer = %+v", row)
				}
				if row.ExecutedAt.Valid == (want == database.RequestStatusOutcomeUnconfirmed) {
					t.Fatalf("unexpected completion timestamp: %+v", row.ExecutedAt)
				}
				if (row.ExecutionError == nil) != (want == database.RequestStatusExecuted) {
					t.Fatalf("status %s, error %v", want, row.ExecutionError)
				}
				if want == database.RequestStatusExecutionFailed && !strings.Contains(*row.ExecutionError, "disk error") {
					t.Fatalf("provider failure detail was lost: %v", row.ExecutionError)
				}
				ev, err := q.ListRequestEventsByRequestID(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if len(ev) != len(before)+outcomeEvents || !reflect.DeepEqual(ev[:len(before)], before) {
					t.Fatalf("request history changed: before %+v, after %+v", before, ev)
				}
				var auditCount int
				if err := db.QueryRow(ctx, "SELECT count(*) FROM action_events WHERE inventory_item_id=$1 AND metadata->>'request_id'=$2", item, id.String()).Scan(&auditCount); err != nil || auditCount != outcomeEvents {
					t.Fatalf("scoped audit events = %d, want %d, err = %v", auditCount, outcomeEvents, err)
				}
				last := ev[len(ev)-1]
				if last.ToStatus != want || last.ActorPrincipalID != nil || string(last.EventKind) != string(want) {
					t.Fatalf("unexpected recovery event %+v", last)
				}
			}
			if _, err := svc.RecoverInterruptedRequests(ctx); err != nil {
				t.Fatal(err)
			}
			assertState(tc.want, 1)
			if _, err := svc.RecoverInterruptedRequests(ctx); err != nil {
				t.Fatal(err)
			}
			assertState(tc.want, 1)
			wantPolls := int32(0)
			if tc.checkpoint {
				wantPolls = 1
			}
			if tc.checkpoint && tc.want == database.RequestStatusOutcomeUnconfirmed {
				wantPolls = 2
				finish.Store(true)
				if _, err := svc.RecoverInterruptedRequests(ctx); err != nil {
					t.Fatal(err)
				}
				assertState(database.RequestStatusExecuted, 2)
				wantPolls++
				if _, err := svc.RecoverInterruptedRequests(ctx); err != nil {
					t.Fatal(err)
				}
				assertState(database.RequestStatusExecuted, 2)
			}
			if polls.Load() != wantPolls {
				t.Fatalf("status polls = %d, want %d", polls.Load(), wantPolls)
			}
		})
	}
}

func TestInactiveRequesterCannotBeApproved(t *testing.T) {
	db := recoveryTestDB(t)
	ctx := context.Background()
	q := database.New(db)
	provider, err := q.CreatePrincipalProvider(ctx, database.CreatePrincipalProviderParams{ProviderType: database.PrincipalProviderTypeProxmox, Name: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	createPrincipal := func(kind, name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := db.QueryRow(ctx, "INSERT INTO principals(provider_id,principal_type,external_id) VALUES($1,$2,$3) RETURNING id", provider, kind, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	reviewer := createPrincipal("user", "reviewer")
	group := createPrincipal("group", "Managers")
	if _, err := db.Exec(ctx, "INSERT INTO management_permission_grants VALUES ($1,'manager')", group); err != nil {
		t.Fatal(err)
	}
	if err := q.InsertGroupMembership(ctx, database.InsertGroupMembershipParams{GroupID: group, MemberID: reviewer}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{db: db, authz: authorization.NewService(db, nil), personalPods: &fakePersonalPodProvisioner{enabled: true}}
	for _, tc := range []struct {
		kind   string
		family database.RequestFamily
	}{
		{RequestKindInventoryVMPower, database.RequestFamilyInventory},
		{RequestKindPersonalPodCreate, database.RequestFamilyPersonalPod},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			requester := createPrincipal("user", tc.kind)
			r, err := q.CreateRequest(ctx, database.CreateRequestParams{Family: tc.family, Kind: tc.kind, RequesterPrincipalID: requester})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(ctx, "UPDATE principals SET status=false WHERE id=$1", requester); err != nil {
				t.Fatal(err)
			}
			if _, _, err := svc.ApproveRequest(ctx, reviewer, r.ID); !errors.Is(err, ErrRequestInactive) {
				t.Fatalf("disabled requester approval = %v", err)
			}
			if _, err := q.GetActivePersonalPodOwner(ctx, requester); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("disabled personal pod owner lookup = %v", err)
			}
			if err := q.RetirePrincipal(ctx, requester); err != nil {
				t.Fatal(err)
			}
			if _, _, err := svc.ApproveRequest(ctx, reviewer, r.ID); !errors.Is(err, ErrRequestInactive) {
				t.Fatalf("retired requester approval = %v", err)
			}
			if row, err := q.GetRequestByID(ctx, r.ID); err != nil || row.Status != database.RequestStatusPending {
				t.Fatalf("approval changed request = %s, %v", row.Status, err)
			}
		})
	}
}
