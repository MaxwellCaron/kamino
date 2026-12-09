package inventory

import (
	"errors"
	"net/http"
	"slices"

	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/handlers/inventoryview"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h *InventoryHandler) poolBindingTarget(c *gin.Context) (uuid.UUID, bool) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return uuid.Nil, false
	}
	if !httpx.RequireManagementPermission(c, h.Authz, principalID, authorization.ManagementPermissionAdministrator) {
		return uuid.Nil, false
	}
	return httpx.ParseItemIDParam(c)
}

func (h *InventoryHandler) GetFolderPoolBinding(c *gin.Context) {
	id, ok := h.poolBindingTarget(c)
	if !ok {
		return
	}
	binding, err := h.Service.FolderPoolBinding(c.Request.Context(), id)
	if err != nil {
		inventoryview.WriteInventoryError(c, err)
		return
	}
	pools, err := h.PX.GetPools(c.Request.Context())
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusBadGateway, "failed to list Proxmox pools", "list pools", err)
		return
	}
	ids := make([]string, 0, len(pools))
	for _, pool := range pools {
		ids = append(ids, pool.PoolID)
	}
	slices.Sort(ids)
	c.JSON(http.StatusOK, gin.H{"pool_id": binding.BoundPoolID, "effective_pool_id": binding.EffectivePoolID, "suggested_pool_id": binding.SuggestedPoolID, "pools": ids})
}

func (h *InventoryHandler) SetFolderPoolBinding(c *gin.Context) {
	id, ok := h.poolBindingTarget(c)
	if !ok {
		return
	}
	var req struct {
		PoolID *string `json:"pool_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "pool_id is required")
		return
	}
	if *req.PoolID == "" {
		h.savePoolBinding(c, id, nil, false)
		return
	}
	pools, err := h.PX.GetPools(c.Request.Context())
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusBadGateway, "failed to list Proxmox pools", "list pools", err)
		return
	}
	if !slices.ContainsFunc(pools, func(p proxmox.Pool) bool { return p.PoolID == *req.PoolID }) {
		httpx.WriteConflict(c, "pool no longer exists in Proxmox")
		return
	}
	h.savePoolBinding(c, id, req.PoolID, false)
}

// An explicit create may own the leaf. An existing pool is only ever referenced.
func (h *InventoryHandler) EnsureFolderProxmoxPool(c *gin.Context) {
	id, ok := h.poolBindingTarget(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	binding, err := h.Service.FolderPoolBinding(ctx, id)
	if err != nil {
		inventoryview.WriteInventoryError(c, err)
		return
	}
	poolID := binding.SuggestedPoolID
	if binding.BoundPoolID != nil {
		poolID = *binding.BoundPoolID
	}
	if poolID == "" {
		httpx.WriteConflict(c, "choose an existing pool for the root folder")
		return
	}
	pools, err := h.PX.GetPools(ctx)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusBadGateway, "failed to list Proxmox pools", "list pools", err)
		return
	}
	exists := slices.ContainsFunc(pools, func(p proxmox.Pool) bool { return p.PoolID == poolID })
	if !exists {
		// Create just the requested pool. Its parent, when present, is separately managed.
		if err := h.PX.CreatePool(ctx, poolID, nil); err != nil {
			httpx.WriteLoggedError(c, http.StatusBadGateway, "could not create the Proxmox pool; check that its parent exists", "create pool", err)
			return
		}
	}
	h.savePoolBinding(c, id, &poolID, !exists)
}
func (h *InventoryHandler) savePoolBinding(c *gin.Context, id uuid.UUID, poolID *string, created bool) {
	if err := h.Service.SetFolderPoolBinding(c.Request.Context(), id, poolID, created); err != nil {
		if errors.Is(err, inventory.ErrPoolAlreadyBound) {
			httpx.WriteConflict(c, err.Error())
			return
		}
		if created {
			httpx.WriteLoggedError(c, http.StatusInternalServerError, "Proxmox created the pool but Kamino could not save its binding", "save created pool binding", err)
			return
		}
		inventoryview.WriteInventoryError(c, err)
		return
	}
	actor, _ := httpx.CurrentPrincipalID(c)
	h.Audit.RecordSuccess(c.Request.Context(), audit.EventParams{ActorPrincipalID: &actor, ActionKind: "folder.pool_binding", TargetKind: "folder", InventoryItemID: &id, Metadata: map[string]any{"pool_id": poolID, "created": created}})
	c.JSON(http.StatusOK, gin.H{"pool_id": poolID, "ok": true})
}
