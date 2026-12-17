package proxmox

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeletePoolsSkipsMissingPools(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodDelete || r.URL.Query().Get("poolid") != "missing-pool" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
		http.Error(w, "pool 'missing-pool' does not exist", http.StatusInternalServerError)
	}))
	defer server.Close()

	if err := NewHTTPTestClient(server).DeletePools(WithServiceCredentials(t.Context()), []string{"missing-pool"}); err != nil {
		t.Fatalf("DeletePools() error = %v", err)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
}

func TestNestedPoolMemberTransferUsesOneTicketedUpdate(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		cookie, err := r.Cookie("PVEAuthCookie")
		if err != nil || cookie.Value != "ticket" || r.Header.Get("CSRFPreventionToken") != "csrf" || r.Header.Get("Authorization") != "" {
			t.Errorf("pool mutation did not use caller ticket")
		}
		if r.Method != http.MethodPut || r.URL.Path != "/api2/json/pools/" || r.FormValue("poolid") != "Lab/Class" || r.FormValue("vms") != "101,102" || r.FormValue("allow-move") != "1" {
			t.Errorf("unexpected transfer: %s %v", r.URL, r.Form)
		}
		writeAPIResponse(t, w, http.StatusOK, nil)
	}))
	defer srv.Close()
	ctx := WithUserTicket(WithServiceCredentials(t.Context()), "session", TicketAuthResult{Ticket: "ticket", CSRF: "csrf", IssuedAt: time.Now()})
	if err := NewHTTPTestClient(srv).UpdatePoolMembers(ctx, "Lab/Class", "vms", []string{"101", "102"}, false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("transfer issued %d requests", calls)
	}
}
