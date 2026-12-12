package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestNativeACLEdit(t *testing.T) {
	const path = "/pool/labs/classroom"
	for _, tt := range []struct {
		name             string
		initial, desired map[string]bool
		fail             string
		want             []string
	}{
		{"deny installed before grants removed", map[string]bool{"Reader": false}, map[string]bool{"NoAccess": true}, "", []string{"+NoAccess:1", "-Reader:0"}},
		{"failed grant retains NoAccess", map[string]bool{"NoAccess": true}, map[string]bool{"Reader": false}, "Reader", []string{"+Reader:0"}},
		{"restore grants before removing deny", map[string]bool{"NoAccess": false}, map[string]bool{"Reader": false}, "", []string{"+Reader:0", "-NoAccess:0"}},
		{"default removes this assignment", map[string]bool{"Reader": false}, map[string]bool{}, "", []string{"-Reader:0"}},
		{"update one propagation flag", map[string]bool{"Reader": false, "Power": false}, map[string]bool{"Reader": false, "Power": true}, "", []string{"+Power:1"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string
			current := map[string]bool{}
			for role, p := range tt.initial {
				current[role] = p
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "PVEAuthCookie=example-ticket" {
					t.Error("missing caller credential")
				}
				var data any
				switch {
				case r.URL.Path == "/api2/json/access/roles":
					data = []AccessRole{{RoleID: "Reader"}, {RoleID: "Power"}, {RoleID: "NoAccess"}}
				case r.URL.Path == "/api2/json/access/acl" && r.Method == "GET":
					rules := []AccessRule{{Path: path, Type: "user", Subject: "other@ad", Role: "Power"}, {Path: "/pool/labs", Type: "user", Subject: "member@ad", Role: "Power"}}
					for role, p := range current {
						prop := 0
						if p {
							prop = 1
						}
						rules = append(rules, AccessRule{Path: path, Type: "user", Subject: "member@ad", Role: role, Propagate: prop})
					}
					data = rules
				case r.URL.Path == "/api2/json/access/acl" && r.Method == "PUT":
					if r.Header.Get("CSRFPreventionToken") != "example-csrf" || r.FormValue("path") != path || r.FormValue("users") != "member@ad" || r.FormValue("groups") != "" {
						t.Error("unexpected assignment scope")
					}
					role := r.FormValue("roles")
					op := "+"
					if r.FormValue("delete") == "1" {
						op = "-"
					}
					calls = append(calls, op+role+":"+r.FormValue("propagate"))
					if role == tt.fail {
						http.Error(w, "provider refused delegation", 403)
						return
					}
					if op == "-" {
						delete(current, role)
					} else {
						current[role] = r.FormValue("propagate") == "1"
					}
				default:
					t.Errorf("unexpected call %s %s", r.Method, r.URL)
					w.WriteHeader(404)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			defer server.Close()
			client := NewHTTPTestClient(server)
			ctx := WithUserTicket(context.Background(), "session", TicketAuthResult{Ticket: "example-ticket", CSRF: "example-csrf", IssuedAt: time.Now()})
			edit := AccessEdit{Type: "user", Subject: "member@ad", Expected: tt.initial, Roles: tt.desired}
			if err := client.EditAccess(ctx, path, edit); (err != nil) != (tt.fail != "") {
				t.Fatalf("edit: %v", err)
			}
			if !slices.Equal(calls, tt.want) {
				t.Fatalf("writes %v, want %v", calls, tt.want)
			}
			calls = nil
			edit.Expected = map[string]bool{"OtherRole": true}
			if err := client.EditAccess(ctx, path, edit); !errors.Is(err, ErrACLChanged) || len(calls) != 0 {
				t.Fatalf("stale edit: %v %v", err, calls)
			}
		})
	}
}

func TestNativeACLRejectsMultipleSubjectsAndRoles(t *testing.T) {
	var client Client
	for _, s := range []string{"a@ad,b@ad", "a@ad b@ad", "a@ad;b@ad", "a@ad\nb@ad", ""} {
		if err := client.SetAccessRole(context.Background(), "/vms/100", "user", s, "Reader", true, false); !errors.Is(err, ErrInvalidACL) {
			t.Errorf("accepted subject %q", s)
		}
		if err := client.SetAccessRole(context.Background(), "/vms/100", "group", "lab", s, true, false); !errors.Is(err, ErrInvalidACL) {
			t.Errorf("accepted role %q", s)
		}
	}
}

func TestPrivilegeRoleCreationAndCollision(t *testing.T) {
	roles := []AccessRole{{RoleID: "Administrator", Privileges: "VM.Audit,VM.PowerMgmt"}, {RoleID: "Kamino_VM_PowerMgmt", Privileges: "VM.PowerMgmt,VM.Audit"}}
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api2/json/access/roles" || r.Header.Get("Cookie") != "PVEAuthCookie=example-ticket" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		if r.Method == "POST" {
			calls++
			if r.FormValue("privs") != "VM.Audit" || r.FormValue("roleid") != "Kamino_VM_Audit" {
				t.Error("unexpected role definition")
			}
			roles = append(roles, AccessRole{RoleID: "Kamino_VM_Audit", Privileges: "VM.Audit"})
			_ = json.NewEncoder(w).Encode(map[string]any{"data": nil})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": roles})
	}))
	defer server.Close()
	client := NewHTTPTestClient(server)
	ctx := WithUserTicket(context.Background(), "session", TicketAuthResult{Ticket: "example-ticket", CSRF: "csrf", IssuedAt: time.Now()})
	edit := AccessEdit{Privileges: map[string]bool{"VM.PowerMgmt": true}, Roles: map[string]bool{"Reader": true}}
	if err := client.resolvePrivilegeAssignments(ctx, roles, edit); !errors.Is(err, ErrInvalidACL) {
		t.Fatalf("collision: %v", err)
	}
	edit.Privileges = map[string]bool{"VM.Audit": false}
	for range 2 {
		if err := client.resolvePrivilegeAssignments(ctx, roles, edit); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 || !edit.Roles["Reader"] {
		t.Fatalf("creation or preservation failed: %d %v", calls, edit.Roles)
	}
	if p, ok := edit.Roles["Kamino_VM_Audit"]; !ok || p {
		t.Fatalf("incorrect assignment %v", edit.Roles)
	}
}

func TestDirectoryACLRuleSources(t *testing.T) {
	const target = "/vms/101"
	rules := []AccessRule{
		{Path: target, Type: "user", Role: "Direct"},
		{Path: "/pool/labs/class", Type: "group", Role: "MemberPool"},
		{Path: "/pool/labs", Type: "group", Role: "ParentPool", Propagate: 1},
		{Path: "/vms", Type: "user", Role: "ParentVMs", Propagate: 1},
		{Path: "/", Type: "group", Role: "Root", Propagate: 1},
		{Path: "/pool/lab", Type: "group", Role: "WrongPool", Propagate: 1},
		{Path: "/pool/labs", Type: "group", Role: "ParentOnly"},
		{Path: target, Type: "token", Role: "Token"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rules})
	}))
	defer server.Close()
	client := NewHTTPTestClient(server)
	direct, upstream, err := client.DirectoryACLRules(WithServiceCredentials(t.Context()), target, "labs/class")
	if err != nil || !slices.Equal(direct, rules[:1]) || !slices.Equal(upstream, rules[1:5]) {
		t.Fatalf("direct %v upstream %v err %v", direct, upstream, err)
	}
}
