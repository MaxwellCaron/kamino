package proxmox

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

type AccessRole struct {
	RoleID     string `json:"roleid"`
	Privileges string `json:"privs"`
}

type AccessRule struct {
	Path      string `json:"path"`
	Type      string `json:"type"`
	Subject   string `json:"ugid"`
	Role      string `json:"roleid"`
	Propagate int    `json:"propagate"`
}

var ErrInvalidACL = errors.New("invalid Proxmox ACL assignment")
var ErrACLChanged = errors.New("the Proxmox assignment changed; reload permissions before saving")

func (c *Client) AccessRoles(ctx context.Context) ([]AccessRole, error) {
	var resp apiResponse[[]AccessRole]
	if err := c.get(ctx, "/api2/json/access/roles", &resp); err != nil {
		return nil, err
	}
	if resp.Data == nil {
		return nil, errors.New("missing Proxmox role listing")
	}
	return resp.Data, nil
}

// ACLRules lists every assignment, including API tokens, on paths where the caller has Permissions.Modify.
func (c *Client) ACLRules(ctx context.Context) ([]AccessRule, error) {
	var resp apiResponse[[]AccessRule]
	if err := c.get(ctx, "/api2/json/access/acl", &resp); err != nil {
		return nil, err
	}
	if resp.Data == nil {
		return nil, errors.New("missing Proxmox ACL listing")
	}
	return resp.Data, nil
}

func (c *Client) AccessRules(ctx context.Context, path string) ([]AccessRule, error) {
	direct, _, err := c.DirectoryACLRules(ctx, path, "")
	return direct, err
}

// DirectoryACLRules includes visible upstream assignments for display. Effective rights
// are resolved by Proxmox, including direct overrides and group membership.
func (c *Client) DirectoryACLRules(ctx context.Context, path, pool string) ([]AccessRule, []AccessRule, error) {
	all, err := c.ACLRules(ctx)
	if err != nil {
		return nil, nil, err
	}
	rules, upstream := []AccessRule{}, []AccessRule{}
	for _, rule := range all {
		if rule.Type != "user" && rule.Type != "group" {
			continue
		}
		if rule.Path == path {
			rules = append(rules, rule)
		} else {
			prefix := strings.TrimSuffix(rule.Path, "/") + "/"
			poolPath := "/pool/" + pool
			guestInPool := pool != "" && strings.HasPrefix(path, "/vms/")
			if (guestInPool && rule.Path == poolPath) || (rule.Propagate != 0 && (strings.HasPrefix(path, prefix) || (guestInPool && strings.HasPrefix(poolPath, prefix)))) {
				upstream = append(upstream, rule)
			}
		}
	}
	return rules, upstream, nil
}

func (c *Client) UserPrivileges(ctx context.Context, path, user string) (map[string]int, error) {
	params := url.Values{"path": {path}, "userid": {user}}
	var resp apiResponse[map[string]map[string]int]
	if err := c.get(ctx, "/api2/json/access/permissions?"+params.Encode(), &resp); err != nil {
		return nil, err
	}
	if resp.Data == nil {
		return nil, errors.New("missing Proxmox permissions")
	}
	privs := resp.Data[path]
	if privs == nil {
		privs = map[string]int{}
	}
	return privs, nil
}

func validACLValue(value string) bool {
	return value != "" && !strings.ContainsAny(value, ",;:!/") && strings.IndexFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// SetAccessRole edits one role assignment. Other principals and roles at this path are untouched.
func (c *Client) SetAccessRole(ctx context.Context, path, kind, subject, role string, propagate, remove bool) error {
	if (kind != "user" && kind != "group") || !validACLValue(subject) || !validACLValue(role) {
		return ErrInvalidACL
	}
	form := map[string]string{"path": path, kind + "s": subject, "roles": role, "propagate": "0"}
	if propagate {
		form["propagate"] = "1"
	}
	if remove {
		form["delete"] = "1"
	}
	return c.put(ctx, "/api2/json/access/acl", form, nil)
}

type AccessEdit struct {
	Privileges map[string]bool `json:"privileges,omitempty"`
	Type       string          `json:"type"`
	Subject    string          `json:"subject"`
	Expected   map[string]bool `json:"expected"`
	Roles      map[string]bool `json:"roles"`
}

func subjectRoles(rules []AccessRule, kind, subject string) map[string]bool {
	roles := map[string]bool{}
	for _, r := range rules {
		if r.Type == kind && r.Subject == subject {
			roles[r.Role] = r.Propagate != 0
		}
	}
	return roles
}

func (c *Client) EditAccess(ctx context.Context, path string, edit AccessEdit) error {
	c.aclEdit.Lock()
	defer c.aclEdit.Unlock()
	if edit.Expected == nil || edit.Roles == nil || (edit.Type != "user" && edit.Type != "group") || !validACLValue(edit.Subject) {
		return ErrInvalidACL
	}
	if _, deny := edit.Roles["NoAccess"]; deny && (len(edit.Roles) != 1 || len(edit.Privileges) != 0) {
		return ErrInvalidACL
	}
	roles, err := c.AccessRoles(ctx)
	if err != nil {
		return err
	}
	valid := map[string]bool{}
	for _, role := range roles {
		valid[role.RoleID] = true
	}
	for role := range edit.Roles {
		if !valid[role] || !validACLValue(role) {
			return ErrInvalidACL
		}
	}
	rules, err := c.AccessRules(ctx, path)
	if err != nil {
		return err
	}
	current := subjectRoles(rules, edit.Type, edit.Subject)
	if !maps.Equal(current, edit.Expected) {
		return ErrACLChanged
	}
	if len(edit.Privileges) > 0 {
		edit.Roles = maps.Clone(edit.Roles)
		if err := c.resolvePrivilegeAssignments(ctx, roles, edit); err != nil {
			return err
		}
	}
	// Install or retain NoAccess across the entire transition. Revoke obsolete grants before adding new ones.
	if propagate, deny := edit.Roles["NoAccess"]; deny {
		if old, ok := current["NoAccess"]; !ok || old != propagate {
			if err := c.SetAccessRole(ctx, path, edit.Type, edit.Subject, "NoAccess", propagate, false); err != nil {
				return err
			}
		}
	}
	for _, role := range slices.Sorted(maps.Keys(current)) {
		if _, keep := edit.Roles[role]; !keep && role != "NoAccess" {
			if err := c.SetAccessRole(ctx, path, edit.Type, edit.Subject, role, false, true); err != nil {
				return err
			}
		}
	}
	for _, role := range slices.Sorted(maps.Keys(edit.Roles)) {
		propagate := edit.Roles[role]
		if old, ok := current[role]; role != "NoAccess" && (!ok || old != propagate) {
			if err := c.SetAccessRole(ctx, path, edit.Type, edit.Subject, role, propagate, false); err != nil {
				return err
			}
		}
	}
	if _, oldDeny := current["NoAccess"]; oldDeny {
		if _, keep := edit.Roles["NoAccess"]; !keep {
			if err := c.SetAccessRole(ctx, path, edit.Type, edit.Subject, "NoAccess", false, true); err != nil {
				return err
			}
		}
	}
	rules, err = c.AccessRules(ctx, path)
	if err != nil {
		return err
	}
	if !maps.Equal(subjectRoles(rules, edit.Type, edit.Subject), edit.Roles) {
		return ErrACLChanged
	}
	return nil
}

func HTTPStatus(err error) int {
	var status *apiStatusError
	if errors.As(err, &status) {
		return status.statusCode
	}
	return 0
}
