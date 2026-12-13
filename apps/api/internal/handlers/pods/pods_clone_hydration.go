package pods

import (
	"context"
	"fmt"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmox/vmstatus"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/google/uuid"
)

func (h *PodsHandler) hydrateClonedPod(
	ctx context.Context,
	q *database.Queries,
	clone database.ClonedPods,
) (clonedPodResponse, error) {
	vms, status, err := h.hydrateClonedPodVMs(ctx, q, clone.ID)
	if err != nil {
		return clonedPodResponse{}, err
	}

	operationStatuses, err := q.ListUnfinishedCloneOperations(ctx, []uuid.UUID{clone.ID})
	if err != nil {
		return clonedPodResponse{}, err
	}
	if len(operationStatuses) > 0 {
		status = cloneOperationStatus(operationStatuses[0].NeedsReview)
	}

	principals, err := q.ListPrincipalDetailsByIDs(ctx, []uuid.UUID{clone.UserPrincipalID})
	if err != nil {
		return clonedPodResponse{}, err
	}
	if len(principals) == 0 {
		return clonedPodResponse{}, fmt.Errorf("clone owner principal not found")
	}
	owner := cloneOwnerFromPrincipal(principals[0])

	network, err := h.clonedPodNetworkMetadata(ctx, clone)
	if err != nil {
		return clonedPodResponse{}, err
	}

	return clonedPodResponse{
		ID:       clone.ID,
		PodID:    clone.PodID,
		Owner:    owner,
		ClonedAt: pgTime(clone.CreatedAt),
		Status:   status,
		Network:  network,
		VMs:      vms,
	}, nil
}

func (h *PodsHandler) hydrateClonedPodVMs(
	ctx context.Context,
	q *database.Queries,
	cloneID uuid.UUID,
) ([]clonedPodVMResponse, string, error) {
	rows, err := q.ListClonedPodVMs(ctx, []uuid.UUID{cloneID})
	if err != nil {
		return nil, "", err
	}
	items, err := h.verifiedCloneMembers(ctx, rows)
	if err != nil {
		return nil, "", err
	}
	response := make([]clonedPodVMResponse, 0, len(rows))
	statuses := make([]string, 0, len(rows))
	for _, member := range rows {
		var item proxmoxinventory.Item
		if member.InventoryItemID != nil {
			item = items[*member.InventoryItemID]
		}
		if item.Guest == nil {
			statuses = append(statuses, "unavailable")
			continue
		}
		guest := item.Guest
		statuses = append(statuses, guest.Status)
		resources := vmstatus.FromGuest(*guest)
		response = append(response, clonedPodVMResponse{
			ID: item.ID, Name: item.Name, Status: guest.Status, Resources: resources, Uptime: &resources.Uptime,
			CPUCount: item.CpuCount, MemoryMB: item.MemoryMb, DiskGB: item.DiskGb,
			HostOctet: member.HostOctet, IsRouter: member.IsRouter, SegmentKey: member.SegmentKey,
			Inventory: clonedPodVMInventoryResponse{ItemID: item.ID},
		})
	}
	return response, clonedPodRuntimeStatus(statuses), nil
}

// A member whose reference was deleted still occupies its slot in the clone definition.
func cloneMember(snapshot *proxmoxinventory.Snapshot, row database.ListClonedPodVMsRow) (proxmoxinventory.Item, bool) {
	if row.InventoryItemID == nil {
		return proxmoxinventory.Item{}, false
	}
	item, err := snapshot.Item(*row.InventoryItemID)
	return item, err == nil && item.Guest != nil && item.UpstreamUUID != uuid.Nil &&
		!proxmox.IsVMIDOnlyIdentity(item.Guest.VMID, item.UpstreamUUID) && item.PinnedGuestType == item.Guest.Type && !item.Guest.IsTemplate() && item.PoolID == row.PoolPath
}

func (h *PodsHandler) verifiedCloneMembers(ctx context.Context, rows []database.ListClonedPodVMsRow) (map[uuid.UUID]proxmoxinventory.Item, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	resources := h.Authz.Resources
	snapshot, err := resources.List(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		if item, ok := cloneMember(snapshot, row); ok {
			ids = append(ids, item.ID)
		}
	}
	return resources.VerifiedGuests(ctx, snapshot, ids)
}

type cloneRuntime struct {
	status  string
	vmCount int32
}

func (h *PodsHandler) cloneRuntimeByID(
	ctx context.Context,
	q *database.Queries,
	cloneIDs []uuid.UUID,
) (map[uuid.UUID]cloneRuntime, error) {
	if len(cloneIDs) == 0 {
		return nil, nil
	}

	vmRows, err := q.ListClonedPodVMs(ctx, cloneIDs)
	if err != nil {
		return nil, err
	}

	items, err := h.verifiedCloneMembers(ctx, vmRows)
	if err != nil {
		return nil, err
	}
	statuses := make(map[uuid.UUID][]string)
	counts := make(map[uuid.UUID]int32)
	for _, row := range vmRows {
		status := "unavailable"
		if row.InventoryItemID != nil {
			if item, ok := items[*row.InventoryItemID]; ok {
				status = item.Guest.Status
				counts[row.ClonedPodID]++
			}
		}
		statuses[row.ClonedPodID] = append(statuses[row.ClonedPodID], status)
	}
	byClone := make(map[uuid.UUID]cloneRuntime, len(cloneIDs))
	for _, id := range cloneIDs {
		byClone[id] = cloneRuntime{status: clonedPodRuntimeStatus(statuses[id]), vmCount: counts[id]}
	}
	operations, err := q.ListUnfinishedCloneOperations(ctx, cloneIDs)
	if err != nil {
		return nil, err
	}
	for _, op := range operations {
		byClone[op.ID] = cloneRuntime{status: cloneOperationStatus(op.NeedsReview), vmCount: counts[op.ID]}
	}
	return byClone, nil
}

func cloneOperationStatus(review bool) string {
	if review {
		return "needs_review"
	}
	return "busy"
}
