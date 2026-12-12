package proxmox

import (
	"context"
	"maps"
	"slices"
	"strings"
)

// PrivilegeRoles reports the exact single-privilege role Kamino can assign or create.
// A conflicting definition belongs to the cluster administrator and is never edited.
func PrivilegeRoles(roles []AccessRole) map[string]string {
	existing := make(map[string]string, len(roles))
	for _, role := range roles {
		existing[role.RoleID] = role.Privileges
	}
	result := make(map[string]string)
	for _, role := range roles {
		for _, priv := range strings.Split(role.Privileges, ",") {
			if priv == "" {
				continue
			}
			id := "Kamino_" + strings.ReplaceAll(priv, ".", "_")
			if value, exists := existing[id]; !exists || value == priv {
				result[priv] = id
			}
		}
	}
	return result
}

func (c *Client) resolvePrivilegeAssignments(ctx context.Context, roles []AccessRole, edit AccessEdit) error {
	available := PrivilegeRoles(roles)
	definitions := map[string]string{}
	for _, role := range roles {
		definitions[role.RoleID] = role.Privileges
	}
	for privilege := range edit.Privileges {
		if available[privilege] == "" {
			return ErrInvalidACL
		}
	}
	for _, privilege := range slices.Sorted(maps.Keys(edit.Privileges)) {
		id := available[privilege]
		if _, exists := definitions[id]; !exists {
			createErr := c.post(ctx, "/api2/json/access/roles", map[string]string{"roleid": id, "privs": privilege}, nil)
			// Another caller may have created this role between the read and the POST.
			refreshed, err := c.AccessRoles(ctx)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(refreshed, func(r AccessRole) bool { return r.RoleID == id && r.Privileges == privilege }) {
				if createErr != nil {
					return createErr
				}
				return ErrACLChanged
			}
		}
		edit.Roles[id] = edit.Privileges[privilege]
	}
	return nil
}
