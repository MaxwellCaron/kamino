package inventory

import (
	"errors"
	"net/http"

	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/handlers/inventoryview"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type createFolderRequest struct {
	ParentID uuid.UUID `json:"parent_id" binding:"required"`
	Name     string    `json:"name" binding:"required"`
}

type updateFolderDetailsRequest struct {
	Name        string  `json:"name" binding:"required"`
	Description *string `json:"description"`
}

type updateFolderVMLimitRequest struct {
	VMLimit *int32 `json:"vm_limit"`
}

// CreateFolder creates a child folder within the inventory tree.
// POST /api/v1/inventory/folders
func (h *InventoryHandler) CreateFolder(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}

	var req createFolderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "invalid request body")
		return
	}

	parent, err := h.Service.GetInventoryItemWithPermissions(c.Request.Context(), principalID, req.ParentID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "parent not found"})
		return
	}
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to authorize folder create", "load inventory parent for folder create", err)
		return
	}
	if !authorization.Mask(parent.AllowedMask).Has(authorization.CreateFolder) {
		httpx.WriteForbidden(c)
		return
	}

	id, err := h.Service.CreateFolder(c.Request.Context(), req.ParentID, req.Name)
	if err != nil && (proxmox.HTTPStatus(err) != 0 || errors.Is(err, proxmox.ErrPoolLeafMustStartWithLetter) || errors.Is(err, proxmox.ErrPoolAlreadyExists)) {
		writeProviderError(c, err)
		return
	}
	if err != nil {
		inventoryview.WriteInventoryError(c, err)
		return
	}

	h.Service.NotifyInventoryChanged(c.Request.Context(), id)
	h.Audit.RecordSuccess(c.Request.Context(), audit.EventParams{
		ActorPrincipalID: &principalID,
		ActionKind:       "folder.create",
		TargetKind:       "folder",
		InventoryItemID:  &id,
		Metadata:         map[string]any{"name": req.Name},
	})
	c.JSON(http.StatusCreated, gin.H{"id": id})
}

// RenameFolder updates the comment on the selected Proxmox pool.
// POST /api/v1/inventory/folders/:id/rename
func (h *InventoryHandler) RenameFolder(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.WriteInvalidRequest(c, "invalid id")
		return
	}

	var req updateFolderDetailsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "invalid request body")
		return
	}

	item, err := h.Service.GetInventoryItemWithPermissions(c.Request.Context(), principalID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "item not found"})
		return
	}
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to authorize folder rename", "load inventory item for folder rename", err)
		return
	}
	if !authorization.Mask(item.AllowedMask).Has(authorization.RenameFolder) {
		httpx.WriteForbidden(c)
		return
	}

	if item.Name != req.Name {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Proxmox pool IDs cannot be renamed"})
		return
	}
	comment := ""
	if req.Description != nil {
		comment = *req.Description
	}
	if err := h.Resources.UpdatePoolDescription(c.Request.Context(), id, comment); err != nil {
		writeProviderError(c, err)
		return
	}
	h.Service.NotifyInventoryChanged(c.Request.Context(), id)
	h.Audit.RecordSuccess(c.Request.Context(), audit.EventParams{ActorPrincipalID: &principalID, ActionKind: "pool.comment", TargetKind: "folder", InventoryItemID: &id})
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// UpdateFolderVMLimit sets or clears a folder's direct VM/template limit.
// PUT /api/v1/inventory/folders/:id/vm-limit
func (h *InventoryHandler) UpdateFolderVMLimit(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.WriteInvalidRequest(c, "invalid id")
		return
	}

	var req updateFolderVMLimitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "invalid request body")
		return
	}

	item, err := h.Service.GetInventoryItemWithPermissions(c.Request.Context(), principalID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "item not found"})
		return
	}
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to authorize folder limit update", "load inventory item for folder limit update", err)
		return
	}
	if !authorization.Mask(item.AllowedMask).Has(authorization.ManagePermissions) {
		httpx.WriteForbidden(c)
		return
	}

	if item.ParentID == nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "set quotas on a Proxmox pool"})
		return
	}
	if err := h.Resources.EnsureFolder(c.Request.Context(), id); err != nil {
		writeProviderError(c, err)
		return
	}
	if err := h.Service.UpdateFolderVMLimit(c.Request.Context(), id, req.VMLimit); err != nil {
		inventoryview.WriteInventoryError(c, err)
		return
	}

	h.Audit.RecordSuccess(c.Request.Context(), audit.EventParams{
		ActorPrincipalID: &principalID,
		ActionKind:       "folder.vm_limit.update",
		TargetKind:       "folder",
		InventoryItemID:  &id,
		Metadata:         map[string]any{"vm_limit": req.VMLimit},
	})
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// DeleteFolder delegates empty-pool deletion to Proxmox.
// DELETE /api/v1/inventory/folders/:id
func (h *InventoryHandler) DeleteFolder(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		httpx.WriteInvalidRequest(c, "invalid id")
		return
	}

	item, err := h.Service.GetInventoryItemWithPermissions(c.Request.Context(), principalID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "item not found"})
		return
	}
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to authorize folder delete", "load inventory item for folder delete", err)
		return
	}
	if !authorization.Mask(item.AllowedMask).Has(authorization.DeleteFolder) {
		httpx.WriteForbidden(c)
		return
	}

	if err := h.Service.EnsureFolderHasNoPodOperation(c.Request.Context(), id); err != nil {
		inventoryview.WriteInventoryError(c, err)
		return
	}

	pool, err := h.Resources.Resolve(c.Request.Context(), id)
	if err != nil {
		writeProviderError(c, err)
		return
	}
	if pool.PoolID == "" {
		httpx.WriteForbidden(c)
		return
	}
	if err := h.Service.EnsureInventorySubtreeDeletable(c.Request.Context(), id); err != nil {
		inventoryview.WriteInventoryError(c, err)
		return
	}
	if err := h.Resources.DeletePool(c.Request.Context(), pool); err != nil {
		writeProviderError(c, err)
		return
	}
	h.Service.NotifyInventoryChanged(c.Request.Context(), id)
	h.Audit.RecordSuccess(c.Request.Context(), audit.EventParams{ActorPrincipalID: &principalID, ActionKind: "pool.delete", TargetKind: "folder", InventoryItemID: &id})
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func writeProviderError(c *gin.Context, err error) {
	if errors.Is(err, proxmox.ErrPoolNotEmpty) || errors.Is(err, proxmox.ErrPoolAlreadyExists) {
		httpx.WriteConflict(c, err.Error())
		return
	}
	if errors.Is(err, proxmox.ErrPoolLeafMustStartWithLetter) {
		httpx.WriteInvalidRequest(c, err.Error())
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "resource unavailable"})
		return
	}
	switch proxmox.HTTPStatus(err) {
	case http.StatusForbidden:
		httpx.WriteForbidden(c)
	case http.StatusUnauthorized:
		httpx.WriteUnauthorized(c)
	case http.StatusNotFound:
		c.JSON(http.StatusNotFound, gin.H{"error": "resource no longer available"})
	case http.StatusBadRequest:
		httpx.WriteLoggedError(c, http.StatusUnprocessableEntity, "Proxmox rejected the resource change", "update provider resource", err)
	default:
		httpx.WriteLoggedError(c, http.StatusBadGateway, "Proxmox could not complete the operation", "access provider resource", err)
	}
}
