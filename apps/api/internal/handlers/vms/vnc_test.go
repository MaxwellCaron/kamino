package vms

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/google/uuid"
)

var _ httpx.LiveSessionValidator = (*handlertest.FakeLiveSessionValidator)(nil)

func TestWatchAuthorization_StaysAliveUntilCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &VNCHandler{Authz: &fakeVMAuthz{}, Sessions: &handlertest.FakeLiveSessionValidator{}}
		ctx, cancel := context.WithCancel(context.Background())
		tick := make(chan time.Time)
		done := make(chan error, 1)
		go func() { done <- h.watchAuthorization(ctx, uuid.New(), uuid.New(), uuid.New(), tick) }()

		for i := 0; i < 3; i++ {
			tick <- time.Now()
		}

		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("watchAuthorization returned early: %v", err)
		default:
		}

		cancel()

		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("expected nil error on cancellation, got %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("watchAuthorization did not stop after cancellation")
		}
	})
}

func TestWatchAuthorization_RevokedFamilyTriggersShutdown(t *testing.T) {
	h := &VNCHandler{
		Authz:    &fakeVMAuthz{},
		Sessions: &handlertest.FakeLiveSessionValidator{Err: errors.New("invalid session")},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tick := make(chan time.Time, 1)
	done := make(chan error, 1)
	go func() { done <- h.watchAuthorization(ctx, uuid.New(), uuid.New(), uuid.New(), tick) }()

	tick <- time.Now()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected non-nil error when the session family is revoked")
		}
	case <-time.After(time.Second):
		t.Fatal("watchAuthorization did not stop after family revocation")
	}
}

func TestWatchAuthorization_RemovedConsoleVMTriggersShutdown(t *testing.T) {
	h := &VNCHandler{
		Authz:    &fakeVMAuthz{requireErr: authorization.ErrForbidden},
		Sessions: &handlertest.FakeLiveSessionValidator{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tick := make(chan time.Time, 1)
	done := make(chan error, 1)
	go func() { done <- h.watchAuthorization(ctx, uuid.New(), uuid.New(), uuid.New(), tick) }()

	tick <- time.Now()

	select {
	case err := <-done:
		if !errors.Is(err, authorization.ErrForbidden) {
			t.Fatalf("expected ErrForbidden when ConsoleVM is removed, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("watchAuthorization did not stop after ConsoleVM removal")
	}
}

func TestWatchAuthorization_BackendErrorFailsClosed(t *testing.T) {
	h := &VNCHandler{
		Authz:    &fakeVMAuthz{},
		Sessions: &handlertest.FakeLiveSessionValidator{Err: errors.New("database unavailable")},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tick := make(chan time.Time, 1)
	done := make(chan error, 1)
	go func() { done <- h.watchAuthorization(ctx, uuid.New(), uuid.New(), uuid.New(), tick) }()

	tick <- time.Now()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected a backend error to fail closed rather than keep the watcher alive")
		}
	case <-time.After(time.Second):
		t.Fatal("watchAuthorization did not stop after a backend error")
	}
}

func TestWatchAuthorization_CancellationStopsPromptly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &VNCHandler{Authz: &fakeVMAuthz{}, Sessions: &handlertest.FakeLiveSessionValidator{}}
		ctx, cancel := context.WithCancel(context.Background())
		tick := make(chan time.Time) // never ticks
		done := make(chan error, 1)
		go func() { done <- h.watchAuthorization(ctx, uuid.New(), uuid.New(), uuid.New(), tick) }()

		synctest.Wait()
		cancel()

		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("expected nil error on cancellation, got %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("watchAuthorization did not stop after cancellation")
		}
	})
}

func TestConsoleProviderUsesCallerTicketForProxyAndWebSocket(t *testing.T) {
	const origin = "https://kamino.test"
	const userTicket = "PVE:alice@ad:signed"
	const consoleTicket = "PVEVNC:alice@ad:console"
	var upgrades atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("PVEAuthCookie")
		if err != nil || cookie.Value != userTicket || r.Header.Get("Authorization") != "" {
			t.Error("console did not use the caller's exclusive credentials")
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api2/json/nodes/node1/qemu/101/vncproxy":
			if r.Method != "POST" || r.Header.Get("CSRFPreventionToken") != "csrf" || r.FormValue("websocket") != "1" {
				t.Error("unexpected VNC proxy request")
			}
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"port": 5901, "ticket": consoleTicket, "password": "vnc-password"}})
		case "/api2/json/nodes/node1/qemu/101/vncwebsocket":
			if r.URL.Query().Get("vncticket") != consoleTicket || r.URL.Query().Get("port") != "5901" {
				t.Error("incorrect VNC handshake parameters")
			}
			up := websocket.Upgrader{}
			conn, err := up.Upgrade(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			upgrades.Add(1)
			kind, data, err := conn.ReadMessage()
			if err != nil {
				t.Error(err)
				return
			}
			if err := conn.WriteMessage(kind, data); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected Proxmox path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	px := proxmox.NewClient(upstream.URL, "service", "secret", false, []string{"node1"})
	h := NewVNCHandler(px, origin)
	item, session, principal := uuid.New(), uuid.New(), uuid.New()
	h.Authz = &fakeVMAuthz{vmRecord: authorization.VMRecord{ProviderOnly: true, InventoryItemID: item, GuestType: "qemu", Vmid: 101, Node: "node1"}}
	live := &handlertest.FakeLiveSessionValidator{}
	h.Sessions = live
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("sessionID", session)
		c.Set("userID", principal)
		ticket := proxmox.TicketAuthResult{UserID: "alice@ad", Ticket: userTicket, CSRF: "csrf", IssuedAt: time.Now()}
		c.Request = c.Request.WithContext(proxmox.WithUserTicket(c.Request.Context(), session.String(), ticket))
		c.Next()
	})
	r.POST("/items/:id/vnc/proxy", h.PostProxy)
	r.GET("/ws", h.WebSocket)
	app := httptest.NewServer(r)
	defer app.Close()
	openConsole := func() *websocket.Conn {
		t.Helper()
		resp, err := http.Post(app.URL+"/items/"+item.String()+"/vnc/proxy", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result struct {
			SessionID string `json:"sessionId"`
			Password  string `json:"password"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || resp.StatusCode != 200 || result.Password != "vnc-password" {
			t.Fatalf("vncproxy returned %d, %v", resp.StatusCode, err)
		}
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(app.URL, "http")+"/ws?sessionId="+result.SessionID, http.Header{"Origin": []string{origin}})
		if err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		return conn
	}
	conn := openConsole()
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("RFB")); err != nil {
		t.Fatal(err)
	}
	kind, data, err := conn.ReadMessage()
	conn.Close()
	if err != nil || kind != websocket.BinaryMessage || string(data) != "RFB" {
		t.Fatalf("invalid console relay %q, %v", data, err)
	}

	live.SetErr(errors.New("revoked"))
	revoked := openConsole()
	defer revoked.Close()
	_, _, err = revoked.ReadMessage()
	if !websocket.IsCloseError(err, websocket.ClosePolicyViolation) || upgrades.Load() != 1 {
		t.Fatalf("revoked session reached console: upgrades=%d err=%v", upgrades.Load(), err)
	}
}
