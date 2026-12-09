package proxmoxprincipals

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

type fakeAccessClient struct {
	users  []proxmox.AccessUser
	groups []proxmox.AccessGroup

	createUserCalls []string
}

func (f *fakeAccessClient) AuthenticateTicket(
	ctx context.Context,
	username, password, defaultRealm string,
) (proxmox.TicketAuthResult, error) {
	_ = ctx
	userid := normalizeManagedUserID(username, defaultRealm)
	if password != "good" {
		return proxmox.TicketAuthResult{}, proxmox.ErrInvalidCredentials
	}
	return proxmox.TicketAuthResult{UserID: userid}, nil
}

func (f *fakeAccessClient) CheckPrincipalListAccess(context.Context, string) error { return nil }

func (f *fakeAccessClient) ListAccessUsers(context.Context) ([]proxmox.AccessUser, error) {
	return append([]proxmox.AccessUser(nil), f.users...), nil
}

func (f *fakeAccessClient) ListAccessGroups(context.Context) ([]proxmox.AccessGroup, error) {
	return append([]proxmox.AccessGroup(nil), f.groups...), nil
}

func (f *fakeAccessClient) CreateAccessUser(
	ctx context.Context,
	userid, comment string,
	enabled bool,
) error {
	_ = ctx
	_ = comment
	_ = enabled
	f.createUserCalls = append(f.createUserCalls, userid)
	f.users = append(f.users, proxmox.AccessUser{UserID: userid, Enable: 1})
	return nil
}

func (f *fakeAccessClient) UpdateAccessUser(
	ctx context.Context,
	userid string,
	update proxmox.AccessUserUpdate,
) error {
	_ = ctx
	for index, user := range f.users {
		if user.UserID == userid {
			if update.Comment != nil {
				f.users[index].Comment = *update.Comment
			}
			if update.FirstName != nil {
				f.users[index].FirstName = *update.FirstName
			}
			if update.LastName != nil {
				f.users[index].LastName = *update.LastName
			}
			if update.Enabled != nil {
				if *update.Enabled {
					f.users[index].Enable = 1
				} else {
					f.users[index].Enable = 0
				}
			}
			return nil
		}
	}
	return principals.ErrPrincipalNotFound
}

func (f *fakeAccessClient) AddAccessUserGroups(
	ctx context.Context,
	userid string,
	groups []string,
) error {
	_ = ctx
	for index, user := range f.users {
		if user.UserID != userid {
			continue
		}
		current := proxmox.ParseAccessGroups(user.Groups)
		for _, group := range groups {
			if !slices.Contains(current, group) {
				current = append(current, group)
			}
		}
		f.users[index].Groups = strings.Join(current, ",")
		return nil
	}
	return principals.ErrPrincipalNotFound
}

func (f *fakeAccessClient) SetAccessUserGroups(
	ctx context.Context,
	userid string,
	groups []string,
) error {
	_ = ctx
	for index, user := range f.users {
		if user.UserID == userid {
			f.users[index].Groups = strings.Join(groups, ",")
			return nil
		}
	}
	return principals.ErrPrincipalNotFound
}

func (f *fakeAccessClient) DeleteAccessUser(context.Context, string) error { return nil }
func (f *fakeAccessClient) CreateAccessGroup(context.Context, string, string) error {
	return nil
}
func (f *fakeAccessClient) UpdateAccessGroup(context.Context, string, string) error { return nil }
func (f *fakeAccessClient) DeleteAccessGroup(context.Context, string) error         { return nil }

func TestEnableDisableUserUpdatesProvider(t *testing.T) {
	client := &fakeAccessClient{
		users: []proxmox.AccessUser{{UserID: "alice@ad", Enable: 0}},
	}

	enabled := true
	if err := client.UpdateAccessUser(context.Background(), "alice@ad", proxmox.AccessUserUpdate{Enabled: &enabled}); err != nil {
		t.Fatalf("UpdateAccessUser(enable) error = %v", err)
	}
	if client.users[0].Enable != 1 {
		t.Fatalf("Enable = %d, want 1", client.users[0].Enable)
	}

	disabled := false
	if err := client.UpdateAccessUser(context.Background(), "alice@ad", proxmox.AccessUserUpdate{Enabled: &disabled}); err != nil {
		t.Fatalf("UpdateAccessUser(disable) error = %v", err)
	}
	if client.users[0].Enable != 0 {
		t.Fatalf("Enable = %d, want 0", client.users[0].Enable)
	}
}

func TestAuthenticateDoesNotWriteDatabase(t *testing.T) {
	client := &fakeAccessClient{}
	service := &Service{
		client:       client,
		defaultRealm: "ad",
	}
	service.sync = NewSync(nil, client)

	result, err := service.Authenticate(context.Background(), "alice", "good")
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if result.ExternalID != "alice@ad" {
		t.Fatalf("ExternalID = %q, want alice@ad", result.ExternalID)
	}
}

func TestPasswordActionsUnsupported(t *testing.T) {
	service := &Service{}
	if err := service.SetPassword(context.Background(), uuid.New(), "secret"); !errors.Is(err, principals.ErrUnsupportedPrincipal) {
		t.Fatalf("SetPassword() = %v", err)
	}
	if err := service.ChangePassword(context.Background(), uuid.New(), "old", "new"); !errors.Is(err, principals.ErrUnsupportedPrincipal) {
		t.Fatalf("ChangePassword() = %v", err)
	}
}

func TestValidateProxmoxUserID(t *testing.T) {
	if err := ValidateProxmoxUserID("alice@ad"); err != nil {
		t.Fatalf("ValidateProxmoxUserID() = %v", err)
	}
	if err := ValidateProxmoxUserID("alice"); err == nil {
		t.Fatalf("expected error for missing realm")
	}
}

func TestNormalizeManagedUserID(t *testing.T) {
	if got := normalizeManagedUserID("alice", "ad"); got != "alice@ad" {
		t.Fatalf("got %q", got)
	}
	if got := normalizeManagedUserID("bob@pam", "ad"); got != "bob@pam" {
		t.Fatalf("got %q", got)
	}
}

func TestAuthenticateMapsInvalidProviderCredentials(t *testing.T) {
	service := &Service{client: &fakeAccessClient{}, defaultRealm: "ad"}
	_, err := service.Authenticate(context.Background(), "alice", "bad")
	if !errors.Is(err, principals.ErrInvalidCredentials) {
		t.Fatalf("Authenticate() = %v, want principal credential error", err)
	}
}
