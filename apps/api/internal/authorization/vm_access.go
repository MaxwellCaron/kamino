package authorization

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) ResolveVMItemID(
	ctx context.Context,
	node string,
	vmid int32,
) (uuid.UUID, error) {
	snap, err := s.Resources.List(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, item := range snap.Items {
		if item.Vmid != nil && *item.Vmid == vmid && *item.Node == node {
			return item.ID, nil
		}
	}
	return uuid.Nil, pgx.ErrNoRows
}

func (s *Service) GetVMRecord(ctx context.Context, itemID uuid.UUID) (VMRecord, error) {
	return s.resolveVMRecord(ctx, itemID, false)
}

func (s *Service) ResolveVMItems(
	ctx context.Context,
	principalID uuid.UUID,
	itemIDs []uuid.UUID,
	required Mask,
	lock bool,
) (map[uuid.UUID]VMItemAccess, error) {
	result := make(map[uuid.UUID]VMItemAccess, len(itemIDs))
	if len(itemIDs) == 0 {
		return result, nil
	}

	for _, id := range itemIDs {
		item, err := s.Resources.AuthorizedItem(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		access := VMItemAccess{Allowed: ActionMask(item).Has(required), HasVM: item.Vmid != nil}
		if access.Allowed && access.HasVM {
			access.Record, err = s.resolveVMRecord(ctx, id, lock && required != PowerVM)
			if err != nil {
				return nil, err
			}
		}
		result[id] = access
	}
	return result, nil
}

func (s *Service) GetVMRecordForUpdate(ctx context.Context, itemID uuid.UUID) (VMRecord, error) {
	return s.resolveVMRecord(ctx, itemID, true)
}

func (s *Service) VisibleStatuses(ctx context.Context) (map[int]string, error) {
	return s.Resources.VisibleStatuses(ctx)
}
