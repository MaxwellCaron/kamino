package proxmoxinventory

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
)

func ticket(user string) context.Context {
	return proxmox.WithUserTicket(context.Background(), user, proxmox.TicketAuthResult{
		UserID: user, Ticket: user, CSRF: "test", IssuedAt: time.Now(),
	})
}

func TestConcurrentInventoryReads(t *testing.T) {
	const users, guestCount = 32, 1200
	guests := make([]proxmox.VM, guestCount)
	for n := range guests {
		guests[n] = proxmox.VM{VMID: 100 + n, Name: fmt.Sprintf("guest-%d", n), Node: "node1", Type: "qemu", Pool: "Teaching/Class", Status: "running"}
	}
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("PVEAuthCookie"); err != nil || r.Header.Get("Authorization") != "" {
			http.Error(w, "expected caller ticket", 403)
			return
		}
		calls.Add(1)
		var data any
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			data = guests
		case "/api2/json/pools":
			data = []proxmox.Pool{{PoolID: "Teaching"}, {PoolID: "Teaching/Class"}}
		case "/api2/json/access/permissions":
			data = map[string]map[string]int{"/": {"VM.Audit": 1, "Pool.Audit": 1}}
		default:
			t.Errorf("unexpected browse endpoint %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer srv.Close()
	var db *pgxpool.Pool
	if os.Getenv("KAMINO_TEST_DATABASE_URL") != "" {
		db = handlertest.NewTestDatabase(t, "../../database/schema/schema.sql")
	}
	s := New(proxmox.NewHTTPTestClient(srv), db)
	start := time.Now()
	var g errgroup.Group
	for n := range users {
		ctx := ticket(fmt.Sprintf("user%d@ad", n))
		for range 2 {
			g.Go(func() error {
				snap, err := s.List(ctx)
				if err != nil {
					return err
				}
				if len(snap.Items) != guestCount+3 {
					return fmt.Errorf("unexpected inventory count %d", len(snap.Items))
				}
				return nil
			})
		}
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	cold := time.Since(start)
	if n := calls.Load(); n != 3*users {
		t.Fatalf("expected three upstream requests per session; got %d", n)
	}
	start = time.Now()
	if _, err := s.List(ticket("user0@ad")); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3*users {
		t.Fatal("warm cache called provider")
	}
	t.Logf("%d guests, %d simultaneous sessions, %d list consumers, %d upstream calls, cold batch %s, warm lookup %s (local HTTP, PostgreSQL=%v)", guestCount, users, 2*users, calls.Load(), cold, time.Since(start), db != nil)
	if _, err := s.List(context.Background()); err == nil {
		t.Fatal("accepted service credentials for browsing")
	}
}

func TestSessionIsolationMoveAndRevocation(t *testing.T) {
	var revoked, moved atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("PVEAuthCookie")
		if err != nil {
			http.Error(w, "missing ticket", 403)
			return
		}
		pool := "Labs/One"
		if moved.Load() {
			pool = "Labs/Two"
		}
		granted := cookie.Value == "admin@pve" || (!revoked.Load() && !moved.Load())
		var data any
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			items := []proxmox.VM{}
			if granted {
				items = append(items, proxmox.VM{VMID: 101, Name: "test", Type: "qemu", Node: "node1", Pool: pool, Status: "running"})
			}
			data = items
		case "/api2/json/pools":
			items := []proxmox.Pool{}
			if granted {
				items = []proxmox.Pool{{PoolID: "Labs"}, {PoolID: pool}}
			}
			data = items
		case "/api2/json/access/permissions":
			paths := map[string]map[string]int{}
			if granted {
				paths["/vms/101"] = map[string]int{"VM.Audit": 0, "VM.Console": 0}
				if cookie.Value == "admin@pve" {
					paths["/vms/101"]["VM.PowerMgmt"] = 0
				}
			}
			data = paths
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer srv.Close()
	s := New(proxmox.NewHTTPTestClient(srv), nil)
	admin, student := ticket("admin@pve"), ticket("learner@ad")
	id := ResourceID("/vms/101")
	item, err := s.Resolve(student, id)
	if err != nil || *item.ParentID != ResourceID("/pool/Labs/One") {
		t.Fatalf("unexpected nested guest: %v", err)
	}
	if _, ok := item.Privileges["VM.PowerMgmt"]; ok {
		t.Fatal("unexpected power grant")
	}
	if _, ok := item.Privileges["VM.Console"]; !ok {
		t.Fatal("non-propagating privilege lost")
	}
	moved.Store(true)
	s.Invalidate()
	if _, err := s.Resolve(student, id); err == nil {
		t.Fatal("student retained access to guest moved out of their pool")
	}
	item, err = s.Resolve(admin, id)
	if err != nil || *item.ParentID != ResourceID("/pool/Labs/Two") {
		t.Fatalf("guest move lost its stable ID: %v", err)
	}
	moved.Store(false)
	s.Invalidate()
	if _, err := s.Resolve(student, id); err != nil {
		t.Fatal(err)
	}
	revoked.Store(true)
	item, err = s.AuthorizedItem(student, id)
	if err != nil || len(item.Privileges) != 0 {
		t.Fatalf("cached grants survived group revocation: %v", err)
	}
	statuses, err := s.VisibleStatuses(student)
	if err != nil || len(statuses) != 0 {
		t.Fatalf("revoked guest status visible: %v", statuses)
	}
	item, err = s.AuthorizedItem(admin, id)
	if _, ok := item.Privileges["VM.PowerMgmt"]; err != nil || !ok {
		t.Fatal("independent Proxmox session lost access")
	}
}

func TestGuestIdentityReference(t *testing.T) {
	db := handlertest.NewTestDatabase(t, "../../database/schema/schema.sql")
	ctx := ticket("root@pam")
	var configs atomic.Int64
	uid := uuid.New()
	const vmid = 842101
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			data = []proxmox.VM{{VMID: vmid, Node: "node1", Type: "qemu", Name: "test-guest", Pool: "Lab/Guests.one"}}
		case "/api2/json/pools/":
			if r.URL.Query().Get("poolid") != "Lab/Guests.one" {
				t.Errorf("unexpected quota pool: %s", r.URL.RawQuery)
			}
			data = []any{map[string]any{"members": []any{map[string]string{"type": "qemu"}, map[string]string{"type": "lxc"}, map[string]string{"type": "storage"}}}}
		case "/api2/json/pools":
			data = []proxmox.Pool{{PoolID: "Lab"}, {PoolID: "Lab/Guests.one"}}
		case "/api2/json/access/permissions":
			data = map[string]any{"/": map[string]int{"VM.Audit": 1}}
		case fmt.Sprintf("/api2/json/nodes/node1/qemu/%d/config", vmid):
			configs.Add(1)
			data = map[string]any{"name": "test-guest", "smbios1": "uuid=" + uid.String()}
		default:
			t.Errorf("unexpected provider request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer srv.Close()
	svc := New(proxmox.NewHTTPTestClient(srv), db)
	item, err := svc.Resolve(ctx, ResourceID(fmt.Sprintf("/vms/%d", vmid)))
	if err != nil {
		t.Fatal(err)
	}
	if configs.Load() != 0 {
		t.Fatal("browsing fetched config")
	}
	refs, err := database.New(db).ListGuestReferences(ctx, []int32{vmid})
	if err != nil || len(refs) != 0 {
		t.Fatalf("browse materialized guest: %+v, %v", refs, err)
	}
	var g errgroup.Group
	for range 3 {
		g.Go(func() error {
			pinned, err := svc.PinGuest(ctx, item, uuid.Nil)
			if err != nil {
				return err
			}
			if pinned != uid {
				return fmt.Errorf("guest identity changed")
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	svc.Invalidate()
	pinned, err := svc.Resolve(ctx, item.ID)
	if err != nil || pinned.UpstreamUUID != uid {
		t.Fatalf("pin did not persist: %+v %v", pinned, err)
	}
	q := database.New(db)
	if err := svc.EnsureFolder(ctx, ResourceID("/pool/Lab")); err != nil {
		t.Fatal(err)
	}
	if err := q.UpdateInventoryFolderVMLimit(ctx, database.UpdateInventoryFolderVMLimitParams{ID: ResourceID("/pool/Lab"), VmLimit: new(int32(2))}); err != nil {
		t.Fatal(err)
	}
	inherited, err := q.EffectivePoolVMLimit(ctx, "Lab/Guests.one")
	if err != nil || inherited != 2 {
		t.Fatalf("inherited quota=%d, error=%v", inherited, err)
	}
	unrelated, err := q.EffectivePoolVMLimit(ctx, "Labs/Guests")
	if err != nil || unrelated != 0 {
		t.Fatalf("quota crossed path boundary: %d, %v", unrelated, err)
	}
	count, err := svc.PoolGuestCount(ctx, "Lab/Guests.one")
	if err != nil || count != 2 {
		t.Fatalf("pool quota counted %d members, error=%v", count, err)
	}

}
