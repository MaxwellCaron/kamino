package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/MaxwellCaron/kamino/internal/auth"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlertest"
	"github.com/MaxwellCaron/kamino/internal/middleware"
	"github.com/MaxwellCaron/kamino/internal/principals/proxmoxprincipals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestRealmLoginChallengeAndSessionRotation(t *testing.T) {
	ctx := context.Background()
	pool := handlertest.NewTestDatabase(t, "../../../database/schema/schema.sql")

	challenge := "PVE:!tfa!" + url.PathEscape(`{"totp":true}`) + ":signed"
	pveTicket := "PVE:alice@ad:signed"
	group := "team"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("interactive request carried service token")
		}
		var data any
		switch r.URL.Path {
		case "/api2/json/access/ticket":
			if r.FormValue("username") != "alice@ad" {
				t.Error("incorrect realm")
			}
			switch {
			case r.FormValue("password") == "secret" && r.FormValue("tfa-challenge") == "":
				data = map[string]any{"username": "alice@ad", "ticket": challenge, "NeedTFA": 1, "CSRFPreventionToken": "first-factor-csrf"}
			case r.FormValue("password") == "totp:123456" && r.FormValue("tfa-challenge") == challenge:
				data = map[string]any{"username": "alice@ad", "ticket": pveTicket, "CSRFPreventionToken": "request-csrf"}
			case r.FormValue("password") == pveTicket && r.FormValue("tfa-challenge") == "":
				pveTicket = "PVE:alice@ad:renewed"
				data = map[string]any{"username": "alice@ad", "ticket": pveTicket, "CSRFPreventionToken": "renewed-csrf"}
			default:
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		case "/api2/json/access/users":
			cookie, err := r.Cookie("PVEAuthCookie")
			if err != nil || cookie.Value != pveTicket {
				t.Error("missing caller ticket")
			}
			data = []map[string]any{{"userid": "alice@ad", "groups": group}}
		default:
			t.Error("unexpected provider path", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	px := proxmox.NewClient(upstream.URL, "service", "token", false, nil)
	jwt, err := auth.NewService(strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessionManager(pool)
	dir := proxmoxprincipals.NewService(pool, px)
	authz := authorization.NewService(pool, nil)
	authz.RealmMembership = dir.Membership
	h := &AuthHandler{Auth: jwt, Sessions: sessions, PX: px, DefaultRealm: "pve", Directory: dir, Authz: authz}
	r := gin.New()
	r.POST("/login", h.Login)
	r.POST("/refresh", h.Refresh)
	r.POST("/logout", h.Logout)
	r.GET("/me", middleware.Auth(jwt, sessions), h.Me)
	cookies := map[string]*http.Cookie{}
	request := func(method, path string, input map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(input)
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		for _, cookie := range w.Result().Cookies() {
			cookies[cookie.Name] = cookie
		}
		return w
	}
	first := request("POST", "/login", map[string]string{"username": "alice@ad", "password": "secret"}, 202)
	if len(cookies) != 0 || strings.Contains(first.Body.String(), "first-factor-csrf") {
		t.Fatal("partial login issued credentials")
	}
	login := request("POST", "/login", map[string]string{"username": "alice@ad", "password": "totp:123456", "challenge": challenge}, 200)
	if strings.Contains(login.Body.String(), pveTicket) || !strings.Contains(login.Body.String(), `"group_count":1`) {
		t.Fatal("unexpected login response", login.Body.String())
	}
	request("GET", "/me", nil, 200)
	var sealed []byte
	var principal uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT provider_ticket, principal_id FROM auth_sessions").Scan(&sealed, &principal); err != nil {
		t.Fatal(err)
	}
	if len(sealed) == 0 || bytes.Contains(sealed, []byte(pveTicket)) {
		t.Fatal("ticket was not encrypted")
	}
	ticket, err := jwt.OpenTicket(principal, sealed)
	if err != nil {
		t.Fatal(err)
	}
	ticket.IssuedAt = time.Now().Add(-90 * time.Minute)
	sealed, err = jwt.SealTicket(principal, ticket)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE auth_sessions SET provider_ticket=$1,created_at=now()-interval '10 minutes'", sealed); err != nil {
		t.Fatal(err)
	}
	oldAccess := cookies[auth.AccessCookieName]
	oldRefresh := cookies[auth.RefreshCookieName]
	group = ""
	refreshed := request("POST", "/refresh", nil, 200)
	if !strings.Contains(refreshed.Body.String(), `"group_count":0`) {
		t.Fatal("removed upstream group remained active")
	}
	if pveTicket != "PVE:alice@ad:renewed" {
		t.Fatal("Proxmox ticket was not renewed")
	}
	if cookies[auth.RefreshCookieName].Value == oldRefresh.Value {
		t.Fatal("did not rotate session")
	}
	request("GET", "/me", nil, 200)
	rotatedAccess := cookies[auth.AccessCookieName]
	cookies[auth.AccessCookieName] = oldAccess
	request("GET", "/me", nil, 401)
	cookies[auth.RefreshCookieName] = oldRefresh
	request("POST", "/logout", nil, 200)
	cookies[auth.AccessCookieName] = rotatedAccess
	request("GET", "/me", nil, 401)
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM auth_sessions WHERE provider_ticket IS NOT NULL").Scan(&count); err != nil || count != 0 {
		t.Fatalf("logout retained %d provider tickets (%v)", count, err)
	}
}
