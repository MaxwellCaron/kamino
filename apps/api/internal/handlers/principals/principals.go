package principals

import (
	"net/http"

	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/principals/proxmoxprincipals"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type PrincipalsHandler struct {
	Directory *proxmoxprincipals.Service
	Authz     *authorization.Service
}

func (h *PrincipalsHandler) requirePrincipalPermission(
	c *gin.Context,
	required authorization.ManagementPermission,
) bool {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return false
	}

	return httpx.RequireManagementPermission(c, h.Authz, principalID, required)
}

func (h *PrincipalsHandler) ListUsers(c *gin.Context) {
	if !h.requirePrincipalPermission(c, authorization.ManagementPermissionManager) {
		return
	}

	users, err := h.Directory.ListUsers(c.Request.Context())
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to fetch users", "list users", err)
		return
	}
	c.JSON(http.StatusOK, users)
}

func (h *PrincipalsHandler) ListGroups(c *gin.Context) {
	if !h.requirePrincipalPermission(c, authorization.ManagementPermissionManager) {
		return
	}

	groups, err := h.Directory.ListGroups(c.Request.Context())
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to fetch groups", "list groups", err)
		return
	}
	c.JSON(http.StatusOK, groups)
}

func (h *PrincipalsHandler) GetUserGroups(c *gin.Context) {
	if !h.requirePrincipalPermission(c, authorization.ManagementPermissionAdministrator) {
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.WriteInvalidRequest(c, "invalid id")
		return
	}

	groups, err := h.Directory.GetUserGroups(c.Request.Context(), id)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to fetch user groups", "get user groups", err)
		return
	}
	c.JSON(http.StatusOK, groups)
}

func (h *PrincipalsHandler) GetGroupMembers(c *gin.Context) {
	if !h.requirePrincipalPermission(c, authorization.ManagementPermissionAdministrator) {
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.WriteInvalidRequest(c, "invalid id")
		return
	}

	members, err := h.Directory.GetGroupMembers(c.Request.Context(), id)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to fetch members", "get group members", err)
		return
	}
	c.JSON(http.StatusOK, members)
}
