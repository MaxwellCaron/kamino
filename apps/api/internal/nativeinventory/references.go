package nativeinventory

import (
	"context"
	"errors"
	"strings"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) EnsureFolder(ctx context.Context, id uuid.UUID) error {
	snap, err := s.List(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := ensureFolder(ctx, database.New(tx), snap, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func ensureFolder(ctx context.Context, q *database.Queries, snap *Snapshot, id uuid.UUID) error {
	item, err := snap.Item(id)
	if err != nil {
		return err
	}
	if item.Kind != database.InventoryItemKindFolder {
		return pgx.ErrNoRows
	}
	if item.ParentID != nil {
		if err := ensureFolder(ctx, q, snap, *item.ParentID); err != nil {
			return err
		}
	}
	var pool *string
	if item.PoolID != "" {
		pool = &item.PoolID
	}
	if err := q.EnsureNativeFolderReference(ctx, database.EnsureNativeFolderReferenceParams{ID: id, ParentID: item.ParentID, Name: item.Name, PoolID: pool}); err != nil {
		return err
	}
	// A same-name historical folder can conflict with the insert. Never attach its
	// pod or quota state to a different provider path implicitly.
	bound, err := q.GetFolderPoolBinding(ctx, id)
	if err != nil {
		return err
	}
	if pool != nil && (bound.BoundPoolID == nil || *bound.BoundPoolID != *pool) {
		return errors.New("native pool reference conflicts with an existing folder")
	}
	return nil
}

// PinGuest stores the guest's observed identity only when a workflow needs a durable
// handle. A reused VMID cannot replace an existing identity.
func (s *Service) PinGuest(ctx context.Context, item Item, expected uuid.UUID) (uuid.UUID, error) {
	if item.UpstreamUUID != uuid.Nil {
		if expected != uuid.Nil && item.UpstreamUUID != expected {
			return uuid.Nil, proxmox.ErrVMIdentityMismatch
		}
		return item.UpstreamUUID, nil
	}
	snap, err := s.List(ctx)
	if err != nil {
		return uuid.Nil, err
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
	if err := ensureFolder(ctx, q, snap, *item.ParentID); err != nil {
		return uuid.Nil, err
	}
	if err := q.EnableProxmoxInventoryImport(ctx); err != nil {
		return uuid.Nil, err
	}
	if err := q.EnsureNativeGuestReference(ctx, database.EnsureNativeGuestReferenceParams{ID: item.ID, ParentID: item.ParentID, Name: item.Name}); err != nil {
		return uuid.Nil, err
	}
	_, err = q.EnsureNativeGuestIdentity(ctx, database.EnsureNativeGuestIdentityParams{
		ID:             item.ID,
		Node:           *item.Node,
		Vmid:           *item.Vmid,
		GuestType:      *item.GuestType,
		UpstreamUuid:   identity.UpstreamUUID,
		ObservedPoolID: item.PoolID,
		IsTemplate:     *item.IsTemplate,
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
	s.Invalidate()
	// A newly created pool may not be visible to its creator. Persist its placement
	// using the parent the caller already resolved.
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	if err := ensureFolder(ctx, q, snap, parent.ID); err != nil {
		return uuid.Nil, err
	}
	id := ResourceID("/pool/" + pool)
	if existing, err := q.GetBoundFolderForPool(ctx, &pool); err == nil {
		id = existing
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	if err := q.EnsureNativeFolderReference(ctx, database.EnsureNativeFolderReferenceParams{ID: id, ParentID: &parent.ID, Name: name, PoolID: &pool}); err != nil {
		return uuid.Nil, err
	}
	if _, err := q.SetFolderPoolBinding(ctx, database.SetFolderPoolBindingParams{PoolID: &pool, FolderID: id, CreatedPool: true}); err != nil {
		return uuid.Nil, err
	}
	return id, tx.Commit(ctx)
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

func (s *Service) RecordCreatedGuest(ctx context.Context, node string, vmid int, expected uuid.UUID) (uuid.UUID, error) {
	s.Invalidate()
	snap, err := s.List(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, item := range snap.Items {
		if item.Vmid != nil && int(*item.Vmid) == vmid && *item.Node == node {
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
	s.Invalidate()
	return database.New(s.db).ClearDeletedPoolSettings(ctx, database.ClearDeletedPoolSettingsParams{ID: item.ID, PoolID: &item.PoolID})
}
