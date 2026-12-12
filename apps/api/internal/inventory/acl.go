package inventory

import (
	"context"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

type ACLEntryInput struct {
	PrincipalID uuid.UUID
	Effect      database.InventoryAceEffect
	Permissions int64
}

func (s *Service) IsProtectedACLPrincipal(principalID uuid.UUID) bool {
	_, ok := s.protectedACLPrincipalIDs[principalID]
	return ok
}

func (s *Service) GetAllInventoryItems(ctx context.Context) ([]database.GetAllInventoryItemsRow, error) {
	if s.Native != nil && proxmox.SessionCacheKey(ctx) != "" {
		snap, err := s.Native.List(ctx)
		if err != nil {
			return nil, err
		}
		rows := make([]database.GetAllInventoryItemsRow, 0, len(snap.Items))
		for _, item := range snap.Items {
			row := database.GetAllInventoryItemsRow{
				ID:                item.ID,
				ParentID:          item.ParentID,
				Kind:              item.Kind,
				Name:              item.Name,
				Description:       item.Description,
				DirectVmLimit:     item.DirectVmLimit,
				EffectiveVmLimit:  item.EffectiveVmLimit,
				VmCount:           item.VmCount,
				Node:              item.Node,
				Vmid:              item.Vmid,
				GuestType:         item.GuestType,
				IsTemplate:        item.IsTemplate,
				Notes:             item.Notes,
				CpuCount:          item.CpuCount,
				MemoryMb:          item.MemoryMb,
				DiskGb:            item.DiskGb,
				LastSeenAt:        item.LastSeenAt,
				ObservationStatus: item.ObservationStatus,
				ObservedPoolID:    item.ObservedPoolID,
			}
			if item.Kind == database.InventoryItemKindFolder && item.PoolID != "" {
				row.ProxmoxPoolID = &item.PoolID
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	return database.New(s.db).GetAllInventoryItems(ctx)
}

func (s *Service) GetVisibleInventoryItems(
	ctx context.Context,
	principalID uuid.UUID,
) ([]database.GetVisibleInventoryItemsForPrincipalRow, error) {
	if s.Native != nil {
		snap, err := s.Native.List(ctx)
		if err != nil {
			return nil, err
		}
		rows := make([]database.GetVisibleInventoryItemsForPrincipalRow, 0, len(snap.Items))
		for _, i := range snap.Items {
			row := database.GetVisibleInventoryItemsForPrincipalRow(i.GetInventoryItemWithPermissionsRow)
			row.AllowedMask = int64(authorization.NativeMask(i) | authorization.View)
			rows = append(rows, row)
		}
		return rows, nil
	}
	q := database.New(s.db)

	isProtected, err := s.hasProtectedAccess(ctx, principalID)
	if err != nil {
		return nil, err
	}
	if isProtected {
		allRows, err := q.GetAllInventoryItems(ctx)
		if err != nil {
			return nil, err
		}
		return toFullAccessInventoryRows(allRows), nil
	}

	treeRows, err := q.GetVisibleInventoryTreeForPrincipal(ctx, principalID)
	if err != nil {
		return nil, err
	}
	return convertTreeRowsToVisibleRows(treeRows), nil
}

func convertTreeRowsToVisibleRows(
	rows []database.GetVisibleInventoryTreeForPrincipalRow,
) []database.GetVisibleInventoryItemsForPrincipalRow {
	result := make([]database.GetVisibleInventoryItemsForPrincipalRow, len(rows))
	for i, r := range rows {
		result[i] = database.GetVisibleInventoryItemsForPrincipalRow(r)
	}
	return result
}

func toFullAccessInventoryRows(
	rows []database.GetAllInventoryItemsRow,
) []database.GetVisibleInventoryItemsForPrincipalRow {
	visibleRows := make([]database.GetVisibleInventoryItemsForPrincipalRow, 0, len(rows))
	for _, row := range rows {
		visibleRows = append(visibleRows, database.GetVisibleInventoryItemsForPrincipalRow{
			ID:                 row.ID,
			ParentID:           row.ParentID,
			Kind:               row.Kind,
			Name:               row.Name,
			Description:        row.Description,
			InheritPermissions: true,
			DirectVmLimit:      row.DirectVmLimit,
			EffectiveVmLimit:   row.EffectiveVmLimit,
			VmCount:            row.VmCount,
			Node:               row.Node,
			Vmid:               row.Vmid,
			GuestType:          row.GuestType,
			IsTemplate:         row.IsTemplate,
			Notes:              row.Notes,
			CpuCount:           row.CpuCount,
			MemoryMb:           row.MemoryMb,
			DiskGb:             row.DiskGb,
			ObservationStatus:  row.ObservationStatus, LastSeenAt: row.LastSeenAt, ObservedPoolID: row.ObservedPoolID,
			AllowedMask: int64(authorization.FullAccessMask),
			DeniedMask:  0,
		})
	}

	return visibleRows
}

func (s *Service) GetInventoryItemByID(ctx context.Context, id uuid.UUID) (database.GetInventoryItemByIDRow, error) {
	if s.Native != nil && proxmox.SessionCacheKey(ctx) != "" {
		item, err := s.Native.Resolve(ctx, id)
		if err != nil {
			return database.GetInventoryItemByIDRow{}, err
		}
		row := database.GetInventoryItemByIDRow{
			ID:                 item.ID,
			ParentID:           item.ParentID,
			Kind:               item.Kind,
			Name:               item.Name,
			Description:        item.Description,
			DirectVmLimit:      item.DirectVmLimit,
			EffectiveVmLimit:   item.EffectiveVmLimit,
			VmCount:            item.VmCount,
			Node:               item.Node,
			Vmid:               item.Vmid,
			GuestType:          item.GuestType,
			IsTemplate:         item.IsTemplate,
			Notes:              item.Notes,
			CpuCount:           item.CpuCount,
			MemoryMb:           item.MemoryMb,
			DiskGb:             item.DiskGb,
			LastSeenAt:         item.LastSeenAt,
			ObservationStatus:  item.ObservationStatus,
			ObservedPoolID:     item.ObservedPoolID,
			InheritPermissions: true,
		}
		if item.Kind == database.InventoryItemKindFolder && item.PoolID != "" {
			row.ProxmoxPoolID = &item.PoolID
		}
		return row, nil
	}
	return database.New(s.db).GetInventoryItemByID(ctx, id)
}

func (s *Service) GetInventoryItemWithPermissions(
	ctx context.Context,
	principalID uuid.UUID,
	id uuid.UUID,
) (database.GetInventoryItemWithPermissionsRow, error) {
	if s.Native != nil {
		item, err := s.Native.AuthorizedItem(ctx, id)
		if err != nil {
			return database.GetInventoryItemWithPermissionsRow{}, err
		}
		row := item.GetInventoryItemWithPermissionsRow
		row.AllowedMask = int64(authorization.NativeMask(item))
		return row, nil
	}
	isProtected, err := s.hasProtectedAccess(ctx, principalID)
	if err != nil {
		return database.GetInventoryItemWithPermissionsRow{}, err
	}
	if isProtected {
		row, err := database.New(s.db).GetInventoryItemByID(ctx, id)
		if err != nil {
			return database.GetInventoryItemWithPermissionsRow{}, err
		}

		return fullAccessInventoryItem(row), nil
	}

	return database.New(s.db).GetInventoryItemWithPermissions(ctx, database.GetInventoryItemWithPermissionsParams{
		PrincipalID:     principalID,
		InventoryItemID: id,
	})
}

func (s *Service) GetInventoryItemsWithPermissions(
	ctx context.Context,
	principalID uuid.UUID,
	ids []uuid.UUID,
) (map[uuid.UUID]database.GetInventoryItemWithPermissionsRow, error) {
	if s.Native != nil {
		result := make(map[uuid.UUID]database.GetInventoryItemWithPermissionsRow, len(ids))
		for _, id := range ids {
			row, err := s.GetInventoryItemWithPermissions(ctx, principalID, id)
			if err != nil {
				return nil, err
			}
			result[id] = row
		}
		return result, nil
	}
	isProtected, err := s.hasProtectedAccess(ctx, principalID)
	if err != nil {
		return nil, err
	}

	result := make(map[uuid.UUID]database.GetInventoryItemWithPermissionsRow, len(ids))

	if isProtected {
		for _, id := range ids {
			row, err := database.New(s.db).GetInventoryItemByID(ctx, id)
			if err != nil {
				return nil, err
			}
			result[row.ID] = fullAccessInventoryItem(row)
		}
		return result, nil
	}

	rows, err := database.New(s.db).GetInventoryItemsWithPermissions(ctx, database.GetInventoryItemsWithPermissionsParams{
		PrincipalID: principalID,
		ItemIds:     ids,
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = database.GetInventoryItemWithPermissionsRow(row)
	}
	return result, nil
}

func fullAccessInventoryItem(row database.GetInventoryItemByIDRow) database.GetInventoryItemWithPermissionsRow {
	return database.GetInventoryItemWithPermissionsRow{
		ID:                 row.ID,
		ParentID:           row.ParentID,
		Kind:               row.Kind,
		Name:               row.Name,
		Description:        row.Description,
		InheritPermissions: row.InheritPermissions,
		DirectVmLimit:      row.DirectVmLimit,
		EffectiveVmLimit:   row.EffectiveVmLimit,
		VmCount:            row.VmCount,
		Node:               row.Node,
		Vmid:               row.Vmid,
		GuestType:          row.GuestType,
		IsTemplate:         row.IsTemplate,
		Notes:              row.Notes,
		CpuCount:           row.CpuCount,
		MemoryMb:           row.MemoryMb,
		DiskGb:             row.DiskGb,
		ObservationStatus:  row.ObservationStatus, LastSeenAt: row.LastSeenAt, ObservedPoolID: row.ObservedPoolID,
		AllowedMask: int64(authorization.FullAccessMask),
		DeniedMask:  0,
	}
}
