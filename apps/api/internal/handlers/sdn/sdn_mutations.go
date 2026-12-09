package sdn

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/gin-gonic/gin"
)

type updateVNetRequest struct {
	Zone         string `json:"zone"`
	Tag          int    `json:"tag"`
	Alias        string `json:"alias"`
	VLANAware    *bool  `json:"vlanaware"`
	IsolatePorts *bool  `json:"isolate_ports"`
}

func intToStr(n int) string {
	return fmt.Sprintf("%d", n)
}

func (h *SDNHandler) ApplySDN(c *gin.Context) {
	if !h.requireSDNPermission(c, authorization.ManagementPermissionAdministrator) {
		return
	}
	principalID, _ := httpx.CurrentPrincipalID(c)

	ctx := c.Request.Context()
	if err := h.PX.ApplySDN(ctx); err != nil {
		h.Audit.RecordFailure(ctx, audit.EventParams{
			ActorPrincipalID: &principalID,
			ActionKind:       "sdn.apply",
			TargetKind:       "sdn",
		}, "apply failed")
		message := "Proxmox reported that SDN activation failed"
		if errors.Is(err, proxmox.ErrOutcomeUnconfirmed) {
			message = "SDN activation is unconfirmed. Check the Proxmox reload task."
		}
		httpx.WriteLoggedError(c, http.StatusBadGateway, message, "apply sdn", err)
		return
	}

	h.Audit.RecordSuccess(ctx, audit.EventParams{
		ActorPrincipalID: &principalID,
		ActionKind:       "sdn.apply",
		TargetKind:       "sdn",
	})
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// UpdateVNet updates an existing SDN virtual network and applies the config.
// PUT /api/v1/sdn/vnets/:vnet
func (h *SDNHandler) UpdateVNet(c *gin.Context) {
	if !h.requireSDNPermission(c, authorization.ManagementPermissionAdministrator) {
		return
	}
	principalID, _ := httpx.CurrentPrincipalID(c)

	vnet := c.Param("vnet")
	if err := proxmox.ValidateVNetID(vnet); err != nil {
		httpx.WriteInvalidRequest(c, err.Error())
		return
	}

	var req updateVNetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "invalid request body")
		return
	}
	if req.Tag > 0 {
		if err := proxmox.ValidateVNetTag(req.Tag); err != nil {
			httpx.WriteInvalidRequest(c, err.Error())
			return
		}
	}

	ctx := c.Request.Context()
	params := make(map[string]string)
	deleteFields := make([]string, 0, 4)

	if req.Zone != "" {
		params["zone"] = req.Zone
	}

	if req.Tag > 0 {
		params["tag"] = intToStr(req.Tag)
	} else {
		deleteFields = append(deleteFields, "tag")
	}

	if req.Alias != "" {
		params["alias"] = req.Alias
	} else {
		deleteFields = append(deleteFields, "alias")
	}

	if req.VLANAware != nil {
		if *req.VLANAware {
			params["vlanaware"] = "1"
		} else {
			deleteFields = append(deleteFields, "vlanaware")
		}
	}

	if req.IsolatePorts != nil {
		if *req.IsolatePorts {
			params["isolate-ports"] = "1"
		} else {
			deleteFields = append(deleteFields, "isolate-ports")
		}
	}

	if len(deleteFields) > 0 {
		params["delete"] = strings.Join(deleteFields, ",")
	}

	if err := h.PX.UpdateVNet(ctx, vnet, params); err != nil {
		httpx.WriteLoggedError(c, http.StatusBadGateway, "failed to update VNet", "update vnet", err)
		return
	}

	h.Audit.RecordSuccess(ctx, audit.EventParams{
		ActorPrincipalID: &principalID,
		ActionKind:       "sdn.vnet.update",
		TargetKind:       "sdn_vnet",
		Metadata:         map[string]any{"vnet": vnet},
	})
	h.finishSingleChange(c)
}

// DeleteVNets deletes multiple SDN virtual networks and applies the config once.
// DELETE /api/v1/sdn/vnets
func (h *SDNHandler) DeleteVNets(c *gin.Context) {
	if !h.requireSDNPermission(c, authorization.ManagementPermissionAdministrator) {
		return
	}
	principalID, _ := httpx.CurrentPrincipalID(c)

	var req bulkDeleteVNetsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.WriteInvalidRequest(c, "invalid request body")
		return
	}

	ctx := c.Request.Context()
	response := bulkDeleteVNetsResponse{
		Deleted: make([]string, 0, len(req.VNets)),
		Failed:  make([]bulkDeleteVNetFailure, 0),
	}

	for _, vnet := range req.VNets {
		if err := proxmox.ValidateVNetID(vnet); err != nil {
			httpx.WriteInvalidRequest(c, err.Error())
			return
		}
	}
	for _, vnet := range req.VNets {
		targets, err := h.Queries.ListTargetsUsingVNet(ctx, vnet)
		if err != nil {
			httpx.LogRequestError(c, "check VNet references", err)
			response.Failed = append(response.Failed, bulkDeleteVNetFailure{ID: vnet, Error: "Could not verify clone target references"})
			continue
		}
		if len(targets) > 0 {
			response.Failed = append(response.Failed, bulkDeleteVNetFailure{ID: vnet, Error: "Referenced by clone target: " + strings.Join(targets, ", ")})
			continue
		}
		if err := h.PX.DeleteVNet(ctx, vnet); err != nil {
			httpx.LogRequestError(c, "delete vnet "+vnet, err)
			response.Failed = append(response.Failed, bulkDeleteVNetFailure{
				ID:    vnet,
				Error: "delete failed",
			})
			h.Audit.RecordFailure(ctx, audit.EventParams{
				ActorPrincipalID: &principalID,
				ActionKind:       "sdn.vnet.delete",
				TargetKind:       "sdn_vnet",
				Metadata:         map[string]any{"vnet": vnet},
			}, "delete failed")
			continue
		}

		response.Deleted = append(response.Deleted, vnet)
		h.Audit.RecordSuccess(ctx, audit.EventParams{
			ActorPrincipalID: &principalID,
			ActionKind:       "sdn.vnet.delete",
			TargetKind:       "sdn_vnet",
			Metadata:         map[string]any{"vnet": vnet},
		})
	}

	response.ApplyStatus, response.Error = applyStagedSDN(ctx, h.PX, shouldApplySDN(c), len(response.Deleted))
	c.JSON(sdnResponseCode(response.Error), response)
}
