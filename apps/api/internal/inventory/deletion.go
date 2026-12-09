package inventory

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type FolderDeletionVM struct {
	InventoryItemID   uuid.UUID
	Node              string
	VMID              int32
	GuestType         string
	UpstreamUUID      uuid.UUID
	ObservedPool      string
	ObservationStatus string
	Name              string
	IsTemplate        bool
}

type FolderDeletionPlan struct {
	ProxmoxVMs   []FolderDeletionVM
	ProxmoxPools []string
}

type deletionBlocker struct {
	BlockerType string
	BlockerName string
}

func blockedError(blockers []deletionBlocker) error {
	if len(blockers) == 0 {
		return nil
	}

	blocker := blockers[0]
	return fmt.Errorf(
		"%w: %s %q references this inventory subtree",
		ErrInventoryItemInUse,
		blocker.BlockerType,
		blocker.BlockerName,
	)
}

func toDeletionBlockers(rows []database.ListInventoryDeletionBlockersInSubtreeRow) []deletionBlocker {
	blockers := make([]deletionBlocker, 0, len(rows))
	for _, row := range rows {
		blockers = append(blockers, deletionBlocker{BlockerType: row.BlockerType, BlockerName: row.BlockerName})
	}
	return blockers
}

func toDeletionBlockersExceptPublishedPod(rows []database.ListInventoryDeletionBlockersInSubtreeExceptPublishedPodRow) []deletionBlocker {
	blockers := make([]deletionBlocker, 0, len(rows))
	for _, row := range rows {
		blockers = append(blockers, deletionBlocker{BlockerType: row.BlockerType, BlockerName: row.BlockerName})
	}
	return blockers
}

// buildFolderDeletionPlan walks id's subtree into VM and pool deletion targets, deepest pools first.
func buildFolderDeletionPlan(
	rows []database.GetAllInventoryItemsRow,
	blockers []deletionBlocker,
	id uuid.UUID,
) (FolderDeletionPlan, error) {
	itemsByID := make(map[uuid.UUID]database.GetAllInventoryItemsRow, len(rows))
	childrenByParent := make(map[uuid.UUID][]uuid.UUID, len(rows))
	for _, row := range rows {
		itemsByID[row.ID] = row
		if row.ParentID != nil {
			childrenByParent[*row.ParentID] = append(childrenByParent[*row.ParentID], row.ID)
		}
	}

	item, ok := itemsByID[id]
	if !ok {
		return FolderDeletionPlan{}, ErrInventoryFolderNotFound
	}
	if item.Kind != database.InventoryItemKindFolder {
		return FolderDeletionPlan{}, ErrInventoryItemNotFolder
	}
	if isManagedRootFolder(item.ParentID) {
		return FolderDeletionPlan{}, ErrInventoryReservedFolder
	}

	if err := blockedError(blockers); err != nil {
		return FolderDeletionPlan{}, err
	}

	var plan FolderDeletionPlan
	var walk func(uuid.UUID) error
	walk = func(itemID uuid.UUID) error {
		current := itemsByID[itemID]
		if current.Kind == database.InventoryItemKindFolder {
			if current.OwnsProxmoxPool && current.ProxmoxPoolID != nil {
				plan.ProxmoxPools = append(plan.ProxmoxPools, *current.ProxmoxPoolID)
			}
			for _, childID := range childrenByParent[itemID] {
				if err := walk(childID); err != nil {
					return err
				}
			}
			return nil
		}

		isTemplate := current.IsTemplate != nil && *current.IsTemplate
		guestType := "qemu"
		if current.GuestType != nil {
			guestType = *current.GuestType
		}
		if current.Node == nil || current.Vmid == nil || current.UpstreamUuid == nil || current.ObservedPoolID == nil || current.ObservationStatus == nil {
			return fmt.Errorf("cannot verify the Proxmox mapping for %q", current.Name)
		}
		plan.ProxmoxVMs = append(plan.ProxmoxVMs, FolderDeletionVM{
			InventoryItemID: current.ID,
			UpstreamUUID:    *current.UpstreamUuid, ObservedPool: *current.ObservedPoolID, ObservationStatus: *current.ObservationStatus,
			Node:       *current.Node,
			VMID:       *current.Vmid,
			GuestType:  guestType,
			Name:       current.Name,
			IsTemplate: isTemplate,
		})
		return nil
	}

	if err := walk(id); err != nil {
		return FolderDeletionPlan{}, err
	}
	sortPoolPathsDeepestFirst(plan.ProxmoxPools)

	return plan, nil
}

func sortPoolPathsDeepestFirst(poolIDs []string) {
	sort.Slice(poolIDs, func(i, j int) bool {
		leftDepth := strings.Count(poolIDs[i], "/")
		rightDepth := strings.Count(poolIDs[j], "/")
		if leftDepth != rightDepth {
			return leftDepth > rightDepth
		}
		return poolIDs[i] < poolIDs[j]
	})
}

func (s *Service) BuildFolderDeletionPlan(ctx context.Context, id uuid.UUID) (FolderDeletionPlan, error) {
	q := database.New(s.db)

	rows, err := q.GetAllInventoryItems(ctx)
	if err != nil {
		return FolderDeletionPlan{}, err
	}

	blockerRows, err := q.ListInventoryDeletionBlockersInSubtree(ctx, id)
	if err != nil {
		return FolderDeletionPlan{}, err
	}

	return buildFolderDeletionPlan(rows, toDeletionBlockers(blockerRows), id)
}

// BuildPublishedPodFolderDeletionPlan is BuildFolderDeletionPlan excluding podID's own blockers, read through the caller's tx.
func (s *Service) BuildPublishedPodFolderDeletionPlan(
	ctx context.Context,
	tx pgx.Tx,
	folderID uuid.UUID,
	podID uuid.UUID,
) (FolderDeletionPlan, error) {
	q := database.New(tx)

	rows, err := q.GetAllInventoryItems(ctx)
	if err != nil {
		return FolderDeletionPlan{}, err
	}

	blockerRows, err := q.ListInventoryDeletionBlockersInSubtreeExceptPublishedPod(ctx, database.ListInventoryDeletionBlockersInSubtreeExceptPublishedPodParams{
		ID:            folderID,
		ExcludedPodID: podID,
	})
	if err != nil {
		return FolderDeletionPlan{}, err
	}

	return buildFolderDeletionPlan(rows, toDeletionBlockersExceptPublishedPod(blockerRows), folderID)
}

func (s *Service) EnsureInventorySubtreeDeletable(ctx context.Context, id uuid.UUID) error {
	blockers, err := database.New(s.db).ListInventoryDeletionBlockersInSubtree(ctx, id)
	if err != nil {
		return err
	}
	return blockedError(toDeletionBlockers(blockers))
}

func (s *Service) DeleteFolder(ctx context.Context, id uuid.UUID) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	q := database.New(tx)

	item, err := q.GetInventoryItemForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInventoryFolderNotFound
	}
	if err != nil {
		return err
	}
	if item.Kind != database.InventoryItemKindFolder {
		return ErrInventoryItemNotFolder
	}
	if isManagedRootFolder(item.ParentID) {
		return ErrInventoryReservedFolder
	}

	if err := q.DeleteInventoryItem(ctx, id); err != nil {
		return err
	}

	s.notifyTx(ctx, tx, id)

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	return nil
}

func (s *Service) DeleteInventoryVM(ctx context.Context, itemID uuid.UUID) error {
	if err := s.EnsureInventorySubtreeDeletable(ctx, itemID); err != nil {
		return err
	}
	if err := database.New(s.db).DeleteInventoryItem(ctx, itemID); err != nil {
		return err
	}

	s.notify(ctx, nil)
	return nil
}
