package inventory

import (
	"errors"
	"net/http"

	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/handlers/inventoryview"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/podnetwork"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type InventoryHandler struct {
	Resources          *proxmoxinventory.Service
	Service            *inventory.Service
	Notifier           *inventory.Notifier
	PX                 *proxmox.Client
	Authz              *authorization.Service
	Audit              *audit.Service
	PodVMAddressReader podVMAddressReader
	NetworkCatalog     *podnetwork.Catalog
}

// GetTree returns the full inventory tree.
// GET /api/v1/inventory/tree
func (h *InventoryHandler) GetTree(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}

	rows, err := h.Service.GetVisibleInventoryItems(c.Request.Context(), principalID)
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to fetch inventory", "load inventory tree", err)
		return
	}
	c.JSON(http.StatusOK, inventoryview.BuildTree(rows, nil))
}

// GetItem returns a single inventory item with VM details.
// GET /api/v1/inventory/items/:id
func (h *InventoryHandler) GetItem(c *gin.Context) {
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

	row, err := h.Service.GetInventoryItemWithPermissions(c.Request.Context(), principalID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "item not found"})
		return
	}
	if err != nil {
		httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to fetch item", "load inventory item", err)
		return
	}
	if !authorization.Mask(row.AllowedMask).Has(authorization.View) {
		c.JSON(http.StatusNotFound, gin.H{"error": "item not found"})
		return
	}

	hasVerifiedReference := false
	if row.Vmid != nil {
		ctx := c.Request.Context()
		resource, err := h.Resources.Resolve(ctx, id)
		if err != nil {
			httpx.WriteLoggedError(c, http.StatusBadGateway, "failed to load guest", "resolve guest", err)
			return
		}
		config, err := h.PX.GetVMConfig(ctx, proxmox.GuestType(*row.GuestType), *row.Node, int(*row.Vmid))
		if err != nil {
			writeProviderError(c, err)
			return
		}
		if resource.UpstreamUUID != uuid.Nil {
			currentIdentity, err := proxmox.ConfigIdentity(proxmox.GuestType(*row.GuestType), config, int(*row.Vmid))
			if err != nil || currentIdentity != resource.UpstreamUUID || resource.PinnedGuestType != *row.GuestType {
				c.JSON(http.StatusConflict, gin.H{"error": "guest identity has changed"})
				return
			}
			hasVerifiedReference = resource.PoolID == resource.PinnedPool && !proxmox.IsVMIDOnlyIdentity(int(*row.Vmid), currentIdentity)
		}
		if notes, ok := config["description"].(string); ok {
			row.Notes = &notes
		}
	}
	item := inventoryview.BuildInventoryItem(row)
	if hasVerifiedReference && item.VM != nil {
		addresses, err := h.loadPodVMAddresses(c.Request.Context(), []uuid.UUID{id})
		if err != nil {
			httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to load guest addresses", "load pod addresses", err)
			return
		}
		item.VM.Addresses = addresses[id]
	}
	c.JSON(http.StatusOK, item)
}
