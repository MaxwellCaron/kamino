package proxmox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestAuthenticateTicketPostsWithoutAuthorization(t *testing.T) {
	var (
		authHeader string
		form       url.Values
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api2/json/access/ticket" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Fatalf("unexpected method: %s", r.Method)
		}
		authHeader = r.Header.Get("Authorization")
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		form = r.PostForm
		writeAPIResponse(t, w, http.StatusOK, map[string]any{
			"username": "alice@ad", "ticket": "PVE:alice@ad:example", "CSRFPreventionToken": "csrf",
		})
	}))
	defer server.Close()

	client := newTestClient(server)
	result, err := client.AuthenticateTicket(context.Background(), "alice", "secret", "ad")
	if err != nil {
		t.Fatalf("AuthenticateTicket() error = %v", err)
	}
	if authHeader != "" {
		t.Fatalf("Authorization header = %q, want empty", authHeader)
	}
	if form.Get("username") != "alice@ad" {
		t.Fatalf("username form value = %q, want alice@ad", form.Get("username"))
	}
	if form.Get("password") != "secret" {
		t.Fatalf("password form value = %q, want secret", form.Get("password"))
	}
	if result.UserID != "alice@ad" {
		t.Fatalf("UserID = %q, want alice@ad", result.UserID)
	}
}

func TestAuthenticateTicketPreservesExplicitRealm(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		if got := r.PostForm.Get("username"); got != "bob@pam" {
			t.Fatalf("username = %q, want bob@pam", got)
		}
		writeAPIResponse(t, w, http.StatusOK, map[string]any{
			"username": "bob@pam", "ticket": "PVE:bob@pam:example", "CSRFPreventionToken": "csrf",
		})
	}))
	defer server.Close()

	client := newTestClient(server)
	result, err := client.AuthenticateTicket(context.Background(), "bob@pam", "secret", "ad")
	if err != nil {
		t.Fatalf("AuthenticateTicket() error = %v", err)
	}
	if result.UserID != "bob@pam" {
		t.Fatalf("UserID = %q, want bob@pam", result.UserID)
	}
}

func TestAuthenticateTicketInvalidCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := newTestClient(server)
	_, err := client.AuthenticateTicket(context.Background(), "alice", "bad", "ad")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("error = %v, want ErrInvalidCredentials", err)
	}
}

func TestListAccessUsersAndGroupsDecodeEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api2/json/access/users":
			if got := r.URL.Query().Get("full"); got != "1" {
				t.Fatalf("full query value = %q, want 1", got)
			}
			writeAPIResponse(t, w, http.StatusOK, []map[string]any{
				{
					"userid":    "alice@ad",
					"comment":   "ops",
					"enable":    1,
					"groups":    "admins,users",
					"firstname": "Alice",
					"lastname":  "Example",
				},
			})
		case "/api2/json/access/groups":
			writeAPIResponse(t, w, http.StatusOK, []map[string]any{
				{
					"groupid": "admins",
					"comment": "admin group",
				},
			})
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(server)
	users, err := client.ListAccessUsers(WithServiceCredentials(t.Context()))
	if err != nil {
		t.Fatalf("ListAccessUsers() error = %v", err)
	}
	if len(users) != 1 || users[0].UserID != "alice@ad" {
		t.Fatalf("users = %#v", users)
	}

	groups, err := client.ListAccessGroups(WithServiceCredentials(t.Context()))
	if err != nil {
		t.Fatalf("ListAccessGroups() error = %v", err)
	}
	if len(groups) != 1 || groups[0].GroupID != "admins" {
		t.Fatalf("groups = %#v", groups)
	}
}

func TestNormalizeProxmoxUserID(t *testing.T) {
	if got := normalizeProxmoxUserID("alice", "ad"); got != "alice@ad" {
		t.Fatalf("normalizeProxmoxUserID(alice) = %q", got)
	}
	if got := normalizeProxmoxUserID("bob@pam", "ad"); got != "bob@pam" {
		t.Fatalf("normalizeProxmoxUserID(bob@pam) = %q", got)
	}
}

func TestParseAccessGroups(t *testing.T) {
	groups := ParseAccessGroups(" admins, users ,,ops ")
	if len(groups) != 3 || groups[0] != "admins" || groups[2] != "ops" {
		t.Fatalf("groups = %#v", groups)
	}
	if ParseAccessGroups("  ") != nil {
		t.Fatalf("expected nil for blank groups")
	}
}

func TestParseAccessUsers(t *testing.T) {
	users := ParseAccessUsers(" root@pam, alice@ad ,, ")
	if len(users) != 2 || users[0] != "root@pam" || users[1] != "alice@ad" {
		t.Fatalf("users = %#v", users)
	}
	if ParseAccessUsers("  ") != nil {
		t.Fatalf("expected nil for blank users")
	}
}

func TestAuthenticateTicketRejectsCredentialsEvenWithTruncatedErrorBody(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(status)
			_, _ = w.Write([]byte("denied"))
		}))
		client := newTestClient(server)
		_, err := client.AuthenticateTicket(context.Background(), "alice", "bad", "ad")
		server.Close()
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("status %d: got %v, want invalid credentials", status, err)
		}
	}
}

func TestUserTicketHeadersAreExclusiveAndExpire(t *testing.T) {
	c := NewClient("http://localhost", "bot@pve!worker", "service-secret", false, nil)
	// Losing request context must fail before either transport path attempts a network request.
	if _, err := c.GetVMs(t.Context()); !errors.Is(err, ErrCredentialsRequired) {
		t.Fatalf("unscoped client request: %v", err)
	}
	if _, err := c.IsVMIDAvailable(t.Context(), 101); !errors.Is(err, ErrCredentialsRequired) {
		t.Fatalf("unscoped VMID request: %v", err)
	}
	if headers := (http.Header{}); c.SetAuthHeaders(WithServiceCredentials(t.Context()), http.MethodGet, headers) != nil || headers.Get("Authorization") != "PVEAPIToken=bot@pve!worker=service-secret" {
		t.Fatal("missing background service credential")
	}
	ticket := TicketAuthResult{UserID: "alice@ad", Ticket: "PVE:alice@ad:signed", CSRF: "csrf", IssuedAt: time.Now()}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
		ctx := WithUserTicket(t.Context(), "session", ticket)
		h := http.Header{"Authorization": []string{"stale-service-token"}}
		if err := c.SetAuthHeaders(ctx, method, h); err != nil {
			t.Fatal(err)
		}
		if SessionCacheKey(ctx) != "session" || h.Get("Authorization") != "" || h.Get("Cookie") != "PVEAuthCookie="+ticket.Ticket {
			t.Fatal("wrong user credential or cache scope")
		}
		if (method != http.MethodGet) != (h.Get("CSRFPreventionToken") == ticket.CSRF) {
			t.Error("wrong CSRF header for", method)
		}
	}
	expired := ticket
	expired.IssuedAt = time.Now().Add(-TicketLifetime)
	partial := ticket
	partial.NeedTFA = true
	for _, invalid := range []TicketAuthResult{expired, partial, {}} {
		headers := http.Header{}
		if err := c.SetAuthHeaders(WithUserTicket(t.Context(), "s", invalid), http.MethodGet, headers); err == nil || len(headers) > 0 {
			t.Fatal("invalid ticket used provider credentials")
		}
	}
}
