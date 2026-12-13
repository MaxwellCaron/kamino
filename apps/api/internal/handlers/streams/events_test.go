package streams

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type fakeEventsAuthz struct {
	mu             sync.Mutex
	isManager      bool
	filterStatuses map[int]string
	filterErr      error
}

var _ eventsAuthz = (*fakeEventsAuthz)(nil)

func TestAuthorizePublishProgressEvent_SkippedAfterManagerRemoved(t *testing.T) {
	principalID := uuid.New()
	authz := &fakeEventsAuthz{isManager: true}
	h := &EventsHandler{Authz: authz}

	send, err := h.authorizePublishProgressEvent(context.Background(), principalID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !send {
		t.Fatal("expected progress event to send while principal is a manager")
	}

	authz.setIsManager(false)

	send, err = h.authorizePublishProgressEvent(context.Background(), principalID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if send {
		t.Fatal("expected progress event to be skipped once Manager is removed")
	}
}

func TestRevokedSessionLosesVMStatusVisibility(t *testing.T) {
	var revoked atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api2/json/cluster/resources" || r.Header.Get("Cookie") != "PVEAuthCookie=ticket" {
			t.Errorf("unexpected provider request %s", r.URL)
		}
		if revoked.Load() {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"node":"node1","vmid":1,"status":"running","type":"qemu"}]}`)
	}))
	defer upstream.Close()
	authz := authorization.NewService(nil, nil, proxmoxinventory.New(proxmox.NewHTTPTestClient(upstream), nil), nil)
	h := &EventsHandler{Authz: authz}
	ctx := proxmox.WithUserTicket(t.Context(), "session", proxmox.TicketAuthResult{Ticket: "ticket", CSRF: "csrf", UserID: "user@pve", IssuedAt: time.Now()})

	visible, err := h.Authz.VisibleStatuses(ctx)
	if err != nil || visible[1] != "running" {
		t.Fatalf("administrator statuses = %v, %v", visible, err)
	}
	revoked.Store(true)
	visible, err = h.Authz.VisibleStatuses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 0 {
		t.Fatalf("revoked administrator still receives statuses: %v", visible)
	}
}

func newTestStreamContext(t *testing.T) (*gin.Context, *httptest.ResponseRecorder, context.CancelFunc) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	ctx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest(http.MethodGet, "/events", nil).WithContext(ctx)
	return c, w, cancel
}

// syncFlusher signals on notify after Flush so tests can safely read the recorder without racing the writer.
type syncFlusher struct {
	http.Flusher
	notify chan struct{}
}

func TestStreamLoop_HeartbeatClosesStreamAfterSessionInvalidated(t *testing.T) {
	c, w, cancel := newTestStreamContext(t)
	defer cancel()

	validator := &handlertest.FakeLiveSessionValidator{}
	h := &EventsHandler{Sessions: validator}

	principalID := uuid.New()
	sessionID := uuid.New()
	tick := make(chan time.Time)
	flushed := make(chan struct{})
	flusher := &syncFlusher{Flusher: w, notify: flushed}

	loopDone := make(chan struct{})
	go func() {
		h.streamLoop(c, principalID, sessionID, flusher, nil, nil, nil, tick)
		close(loopDone)
	}()

	tick <- time.Now()
	<-flushed
	writtenBeforeInvalidation := w.Body.Len()
	if writtenBeforeInvalidation == 0 {
		t.Fatal("expected a heartbeat to be written while the session is valid")
	}

	validator.SetErr(errors.New("invalid session"))
	tick <- time.Now()

	select {
	case <-loopDone:
	case <-time.After(time.Second):
		t.Fatal("streamLoop did not exit after the session became invalid")
	}

	if w.Body.Len() != writtenBeforeInvalidation {
		t.Fatal("expected no further writes to the stream after invalidation")
	}
}

func (f *fakeEventsAuthz) IsManager(_ context.Context, _ uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.isManager, nil
}

func (f *fakeEventsAuthz) VisibleStatuses(ctx context.Context) (map[int]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.filterErr != nil {
		return nil, f.filterErr
	}
	return f.filterStatuses, nil
}

func (f *fakeEventsAuthz) setIsManager(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.isManager = v
}

func (f *syncFlusher) Flush() {
	f.Flusher.Flush()
	f.notify <- struct{}{}
}
