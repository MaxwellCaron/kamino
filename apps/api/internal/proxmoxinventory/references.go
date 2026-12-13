package proxmoxinventory

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) EnsureFolder(ctx context.Context, id uuid.UUID) error {
	item, err := s.Resolve(ctx, id)
	if err != nil {
		return err
	}
	if item.Kind != database.InventoryItemKindFolder {
		return pgx.ErrNoRows
	}
	bound, err := database.New(s.db).EnsurePoolReference(ctx, database.EnsurePoolReferenceParams{
		ID: id, PoolPath: item.PoolID, Name: item.Name,
	})
	if err == nil && bound != id {
		return errors.New("pool reference changed")
	}
	return err
}

// PinGuest stores the guest's observed identity only when a workflow needs a durable
// handle. A reused VMID cannot replace an existing identity.
func (s *Service) PinGuest(ctx context.Context, item Item, expected uuid.UUID) (uuid.UUID, error) {
	if item.PinnedGuestType != "" && item.PinnedGuestType != *item.GuestType {
		return uuid.Nil, proxmox.ErrVMIdentityMismatch
	}
	if item.UpstreamUUID != uuid.Nil && expected == uuid.Nil {
		return item.UpstreamUUID, nil
	}
	identity, err := s.px.GetVMIdentity(ctx, proxmox.GuestType(*item.GuestType), *item.Node, int(*item.Vmid))
	if err != nil {
		return uuid.Nil, err
	}
	if expected != uuid.Nil && identity.UpstreamUUID != expected {
		return uuid.Nil, proxmox.ErrVMIdentityMismatch
	}
	if identity.UpstreamUUID == uuid.Nil || proxmox.IsVMIDOnlyIdentity(int(*item.Vmid), identity.UpstreamUUID) {
		return uuid.Nil, proxmox.ErrVMIdentityNotConfigured
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	if err := q.EnsureGuestReference(ctx, database.EnsureGuestReferenceParams{ID: item.ID, PoolPath: item.PoolID, Name: item.Name, Owned: expected != uuid.Nil}); err != nil {
		return uuid.Nil, err
	}
	_, err = q.EnsureGuestIdentity(ctx, database.EnsureGuestIdentityParams{
		ID:           item.ID,
		Node:         *item.Node,
		Vmid:         *item.Vmid,
		GuestType:    *item.GuestType,
		UpstreamUuid: identity.UpstreamUUID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, proxmox.ErrVMIdentityMismatch
	}
	if err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	s.Invalidate()
	return identity.UpstreamUUID, nil
}

func PoolPath(parent Item, name string) (string, error) {
	if name == "" || strings.Contains(name, "/") || parent.Kind != database.InventoryItemKindFolder {
		return "", errors.New("invalid pool name or parent")
	}
	return strings.TrimPrefix(parent.PoolID+"/"+name, "/"), nil
}

func (s *Service) CreatePool(ctx context.Context, parentID uuid.UUID, name string, description *string) (uuid.UUID, error) {
	snap, err := s.List(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	parent, err := snap.Item(parentID)
	if err != nil {
		return uuid.Nil, err
	}
	pool, err := PoolPath(parent, name)
	if err != nil {
		return uuid.Nil, err
	}
	if err := s.px.CreatePool(ctx, pool, description); err != nil {
		return uuid.Nil, err
	}
	defer s.Invalidate()
	return database.New(s.db).EnsurePoolReference(ctx, database.EnsurePoolReferenceParams{
		ID: ResourceID("/pool/" + pool), PoolPath: pool, Name: name, Owned: true,
	})
}

func (s *Service) PoolGuestCount(ctx context.Context, poolID string) (int32, error) {
	return s.px.CountPoolGuests(ctx, poolID)
}

func (s *Service) UpdatePoolDescription(ctx context.Context, id uuid.UUID, comment string) error {
	item, err := s.Resolve(ctx, id)
	if err != nil {
		return err
	}
	if item.PoolID == "" || item.Kind != database.InventoryItemKindFolder {
		return errors.New("a Proxmox pool is required")
	}
	if err := s.px.UpdatePoolComment(ctx, item.PoolID, comment); err != nil {
		return err
	}
	s.Invalidate()
	return nil
}

func (s *Service) RecordCreatedGuest(ctx context.Context, node string, vmid int, expected uuid.UUID, pool string) (uuid.UUID, error) {
	s.Invalidate()
	snap, err := s.List(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, item := range snap.Items {
		if item.Vmid != nil && int(*item.Vmid) == vmid && *item.Node == node {
			if item.PoolID != pool {
				return uuid.Nil, fmt.Errorf("VM %d is outside its intended pool %q", vmid, pool)
			}
			if _, err := s.PinGuest(ctx, item, expected); err != nil {
				return uuid.Nil, err
			}
			return item.ID, nil
		}
	}
	return uuid.Nil, pgx.ErrNoRows
}

func (s *Service) DeletePool(ctx context.Context, item Item) error {
	if item.Kind != database.InventoryItemKindFolder || item.PoolID == "" {
		return errors.New("a Proxmox pool is required")
	}
	if err := s.px.DeletePool(ctx, item.PoolID); err != nil {
		return err
	}
	defer s.Invalidate()
	return database.New(s.db).ClearDeletedPoolSettings(ctx, database.ClearDeletedPoolSettingsParams{ID: item.ID, PoolID: item.PoolID})
}

type PodNetworkScope struct {
	database.GetPodNetworkScopeForPoolRow
	RouterNode *string
}

func (s *Service) GetPodNetworkScopeForInventoryItem(ctx context.Context, id uuid.UUID) (PodNetworkScope, error) {
	snapshot, err := s.List(ctx)
	if err != nil {
		return PodNetworkScope{}, err
	}
	item, err := snapshot.Item(id)
	if err != nil {
		return PodNetworkScope{}, errors.New("resource unavailable for network scope lookup")
	}
	row, err := database.New(s.db).GetPodNetworkScopeForPool(ctx, item.PoolID)
	scope := PodNetworkScope{GetPodNetworkScopeForPoolRow: row}
	if err == nil && row.RouterItemID != nil {
		routers, verifyErr := s.VerifiedGuests(ctx, snapshot, []uuid.UUID{*row.RouterItemID})
		if verifyErr != nil {
			return PodNetworkScope{}, verifyErr
		}
		if router, ok := routers[*row.RouterItemID]; ok && router.PoolID == router.PinnedPool {
			scope.RouterNode = router.Node
		}
	}
	return scope, err
}
