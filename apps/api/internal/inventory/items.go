package inventory

import (
	"context"

	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/google/uuid"
)

func (s *Service) GetAllInventoryItems(ctx context.Context) ([]proxmoxinventory.Row, error) {
	snap, err := s.Resources.List(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]proxmoxinventory.Row, 0, len(snap.Items))
	for _, item := range snap.Items {
		rows = append(rows, item.Row)
	}
	return rows, nil
}

func (s *Service) GetVisibleInventoryItems(
	ctx context.Context,
	principalID uuid.UUID,
) ([]proxmoxinventory.Row, error) {
	snap, err := s.Resources.List(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]proxmoxinventory.Row, 0, len(snap.Items))
	for _, i := range snap.Items {
		row := i.Row
		row.AllowedMask = int64(authorization.ActionMask(i) | authorization.View)
		rows = append(rows, row)
	}
	return rows, nil
}

func (s *Service) GetInventoryItemByID(ctx context.Context, id uuid.UUID) (proxmoxinventory.Row, error) {
	item, err := s.Resources.Resolve(ctx, id)
	if err != nil {
		return proxmoxinventory.Row{}, err
	}
	return item.Row, nil
}

func (s *Service) GetInventoryItemWithPermissions(
	ctx context.Context,
	principalID uuid.UUID,
	id uuid.UUID,
) (proxmoxinventory.Row, error) {
	item, err := s.Resources.AuthorizedItem(ctx, id)
	if err != nil {
		return proxmoxinventory.Row{}, err
	}
	row := item.Row
	row.AllowedMask = int64(authorization.ActionMask(item))
	return row, nil
}
