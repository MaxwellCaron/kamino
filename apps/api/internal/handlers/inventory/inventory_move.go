package inventory

import (
	"net/http"
	"strconv"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/handlers/inventoryview"
	"github.com/MaxwellCaron/kamino/internal/handlers/vmaccess"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type moveInventoryItemRequest struct {
	ItemID   uuid.UUID `json:"item_id" binding:"required"`
	ParentID uuid.UUID `json:"parent_id" binding:"required"`
}

type moveInventoryItemsRequest struct {
	ItemIDs  []uuid.UUID `json:"item_ids" binding:"required"`
	ParentID uuid.UUID   `json:"parent_id" binding:"required"`
}

func (h *InventoryHandler) MoveItem(c *gin.Context) {
	var req moveInventoryItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "invalid request body")
		return
	}
	h.moveGuests(c, []uuid.UUID{req.ItemID}, req.ParentID)
}

func (h *InventoryHandler) MoveItems(c *gin.Context) {
	var req moveInventoryItemsRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.ItemIDs) == 0 {
		httpx.WriteInvalidRequest(c, "select at least one guest and a destination")
		return
	}
	h.moveGuests(c, req.ItemIDs, req.ParentID)
}

func (h *InventoryHandler) moveGuests(c *gin.Context, ids []uuid.UUID, dest uuid.UUID) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}
	ctx := c.Request.Context()
	target, err := h.Resources.Resolve(ctx, dest)
	if err != nil {
		writeProviderError(c, err)
		return
	}
	if target.Kind != database.InventoryItemKindFolder {
		httpx.WriteInvalidRequest(c, "destination must be a pool")
		return
	}
	members := map[string][]string{}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		item, err := h.Resources.AuthorizedItem(ctx, id)
		if err != nil {
			writeProviderError(c, err)
			return
		}
		if item.Vmid == nil {
			httpx.WriteInvalidRequest(c, "Proxmox pool IDs cannot be moved")
			return
		}
		if !authorization.ActionMask(item).Has(authorization.MoveVM) {
			httpx.WriteForbidden(c)
			return
		}
		if item.PoolID == target.PoolID {
			continue
		}
		record, err := h.Authz.GetVMRecordForUpdate(ctx, id)
		if err != nil {
			writeProviderError(c, err)
			return
		}
		if _, reqErr := vmaccess.VerifyVMRecordIdentity(ctx, h.PX, record); reqErr != nil {
			httpx.WriteRequestError(c, reqErr)
			return
		}
		pool := target.PoolID
		if pool == "" {
			pool = item.PoolID
		}
		members[pool] = append(members[pool], strconv.Itoa(int(*item.Vmid)))
	}
	if target.PoolID != "" && len(members) > 0 {
		reservation, err := h.Service.ReserveFolderVMCapacity(ctx, dest, int32(len(members[target.PoolID])), "pool_move")
		if err != nil {
			inventoryview.WriteInventoryError(c, err)
			return
		}
		if reservation != nil {
			defer reservation.Release(ctx)
		}
	}
	for pool, vmids := range members {
		if err := h.PX.MovePoolMembers(ctx, pool, vmids, target.PoolID == ""); err != nil {
			writeProviderError(c, err)
			return
		}
		h.Service.NotifyInventoryChanged(ctx, dest)
		h.Audit.RecordSuccess(ctx, audit.EventParams{ActorPrincipalID: &principalID, ActionKind: "pool.move_members", TargetKind: "folder", InventoryItemID: &dest, Metadata: map[string]any{"vmids": vmids, "pool": pool, "remove": target.PoolID == ""}})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
