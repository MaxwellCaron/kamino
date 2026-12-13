package inventory

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/handlers/vmaccess"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func writeACLError(c *gin.Context, err error) {
	status := proxmox.HTTPStatus(err)
	switch {
	case errors.Is(err, proxmox.ErrInvalidACL):
		httpx.WriteInvalidRequest(c, err.Error())
	case errors.Is(err, proxmox.ErrACLChanged):
		httpx.WriteConflict(c, err.Error())
	case errors.Is(err, pgx.ErrNoRows), status == 404:
		c.JSON(404, gin.H{"error": "resource not found"})
	case status == 401 || status == 403:
		c.JSON(status, gin.H{"error": "Proxmox denied access"})
	default:
		httpx.WriteLoggedError(c, http.StatusBadGateway, "Proxmox could not confirm the permissions. Reload before editing again.", "Proxmox ACL", err)
	}
}

func (h *InventoryHandler) aclTarget(c *gin.Context) (uuid.UUID, string, string, bool) {
	id, ok := httpx.ParseItemIDParam(c)
	if !ok {
		return uuid.Nil, "", "", false
	}
	item, err := h.Resources.Resolve(c.Request.Context(), id)
	if err != nil {
		writeACLError(c, err)
		return uuid.Nil, "", "", false
	}
	if c.Request.Method == http.MethodPut && item.UpstreamUUID != uuid.Nil && item.Vmid != nil {
		record := authorization.VMRecord{InventoryItemID: id, Node: *item.Node, Vmid: *item.Vmid, GuestType: *item.GuestType, UpstreamUUID: item.UpstreamUUID}
		if _, err := vmaccess.VerifyVMRecordIdentity(c.Request.Context(), h.PX, record); err != nil {
			httpx.WriteRequestError(c, err)
			return uuid.Nil, "", "", false
		}
	}
	return id, item.Path, item.PoolID, true
}

func (h *InventoryHandler) GetACL(c *gin.Context) {
	_, path, pool, ok := h.aclTarget(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	if user := c.Query("userid"); user != "" {
		privs, err := h.PX.UserPrivileges(ctx, path, user)
		if err != nil {
			writeACLError(c, err)
			return
		}
		c.JSON(200, privs)
		return
	}
	rules, inherited, err := h.PX.DirectoryACLRules(ctx, path, pool)
	if err != nil {
		writeACLError(c, err)
		return
	}
	roles, err := h.PX.AccessRoles(ctx)
	if err != nil {
		writeACLError(c, err)
		return
	}
	users, err := h.PX.ListAccessUsers(ctx)
	if err != nil {
		writeACLError(c, err)
		return
	}
	groups, err := h.PX.ListAccessGroups(ctx)
	if err != nil {
		writeACLError(c, err)
		return
	}
	userIDs, groupIDs := []string{}, []string{}
	for _, user := range users {
		userIDs = append(userIDs, user.UserID)
	}
	for _, group := range groups {
		groupIDs = append(groupIDs, group.GroupID)
	}
	for _, rule := range rules {
		if rule.Type == "user" {
			userIDs = append(userIDs, rule.Subject)
		} else {
			groupIDs = append(groupIDs, rule.Subject)
		}
	}
	slices.Sort(userIDs)
	slices.Sort(groupIDs)
	slices.SortFunc(roles, func(a, b proxmox.AccessRole) int { return strings.Compare(a.RoleID, b.RoleID) })
	permissions, err := h.PX.EffectivePermissions(ctx, "/access")
	if err != nil {
		writeACLError(c, err)
		return
	}
	_, canCreate := permissions["/access"]["Sys.Modify"]
	c.JSON(200, gin.H{"privilege_roles": proxmox.PrivilegeRoles(roles), "inherited_rules": inherited, "can_create_roles": canCreate, "path": path, "rules": rules, "roles": roles, "users": slices.Compact(userIDs), "groups": slices.Compact(groupIDs)})
}

func (h *InventoryHandler) UpdateACL(c *gin.Context) {
	actor, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}
	id, path, _, ok := h.aclTarget(c)
	if !ok {
		return
	}
	var edit proxmox.AccessEdit
	if err := c.ShouldBindJSON(&edit); err != nil {
		httpx.WriteInvalidRequest(c, "invalid ACL assignment")
		return
	}
	kind := "folder"
	if strings.HasPrefix(path, "/vms/") {
		kind = "vm"
	}
	event := audit.EventParams{
		ActorPrincipalID: &actor, ActionKind: "acl.update", TargetKind: kind, InventoryItemID: &id,
		Metadata: map[string]any{"path": path, "type": edit.Type, "subject": edit.Subject, "requested_roles": edit.Roles, "requested_privileges": edit.Privileges},
	}
	ctx := c.Request.Context()
	err := h.PX.EditAccess(ctx, path, edit)
	h.Resources.Invalidate()
	if err != nil {
		h.Audit.RecordFailure(ctx, event, err.Error())
		writeACLError(c, err)
		return
	}
	h.Audit.RecordSuccess(ctx, event)
	c.Status(http.StatusNoContent)
}

func (h *InventoryHandler) ListAccessRoles(c *gin.Context) {
	roles, err := h.PX.AccessRoles(c.Request.Context())
	if err != nil {
		writeACLError(c, err)
		return
	}
	c.JSON(http.StatusOK, roles)
}
