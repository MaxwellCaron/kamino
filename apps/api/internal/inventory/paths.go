package inventory

import (
	"context"
	"errors"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/inventory/poolmapping"
	"github.com/MaxwellCaron/kamino/internal/names"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type FolderPlacement struct {
	FolderID uuid.UUID
	PoolID   string
}

func normalizeFolderPath(path []string) ([]string, error) {
	normalized := make([]string, 0, len(path))
	for _, segment := range path {
		name := names.Normalize(segment)
		if err := names.ValidateFolder(name); err != nil {
			return nil, err
		}
		normalized = append(normalized, name)
	}

	return normalized, nil
}

func ensureFolderChild(
	ctx context.Context,
	q *database.Queries,
	parentID uuid.UUID,
	name string,
) (uuid.UUID, bool, error) {
	id, err := q.GetChildFolderByName(ctx, database.GetChildFolderByNameParams{
		ParentID: &parentID,
		Name:     name,
	})
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, err
	}

	if err := ensureFolderDepthForCreate(ctx, q, parentID); err != nil {
		return uuid.Nil, false, err
	}

	id, err = q.CreateChildFolder(ctx, database.CreateChildFolderParams{
		ParentID: &parentID,
		Name:     name,
	})
	if err != nil {
		if !isUniqueViolation(err) {
			return uuid.Nil, false, err
		}

		id, err = q.GetChildFolderByName(ctx, database.GetChildFolderByNameParams{
			ParentID: &parentID,
			Name:     name,
		})
		if err != nil {
			return uuid.Nil, false, err
		}
		return id, false, nil
	}

	return id, true, nil
}

func (s *Service) EnsureFolderPath(ctx context.Context, path []string) (uuid.UUID, error) {
	return s.EnsureFolderPathWithDescription(ctx, path, nil)
}

func (s *Service) EnsureFolderPathWithDescription(ctx context.Context, path []string, description *string) (uuid.UUID, error) {
	if s.Native != nil {
		current, err := s.nativeRoot(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		for index, segment := range path {
			var comment *string
			if index == len(path)-1 {
				comment = description
			}
			current, err = s.EnsureChildFolderWithDescription(ctx, current, segment, comment)
			if err != nil {
				return uuid.Nil, err
			}
		}
		return current, nil
	}
	normalizedPath, err := normalizeFolderPath(path)
	if err != nil {
		return uuid.Nil, err
	}

	normalizedDescription, err := NormalizeFolderDescription(description)
	if err != nil {
		return uuid.Nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)

	q := database.New(tx)
	rows, err := q.GetAllInventoryItems(ctx)
	if err != nil {
		return uuid.Nil, err
	}

	rootID := poolmapping.FindManagedRootFolderID(rows)
	created := false
	if rootID == nil {
		id, err := q.CreateRootFolder(ctx, poolmapping.RootFolderName)
		if err != nil {
			return uuid.Nil, err
		}
		rootID = &id
		created = true
	}

	currentID := *rootID
	for _, segment := range normalizedPath {
		nextID, didCreate, err := ensureFolderChild(ctx, q, currentID, segment)
		if err != nil {
			return uuid.Nil, err
		}
		currentID = nextID
		created = created || didCreate
	}

	if normalizedDescription != nil {
		if err := q.UpdateInventoryFolderDescription(ctx, database.UpdateInventoryFolderDescriptionParams{
			Description: normalizedDescription,
			ID:          currentID,
		}); err != nil {
			return uuid.Nil, err
		}
	}

	if created || normalizedDescription != nil {
		s.notifyTx(ctx, tx, currentID)
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}

	return currentID, nil
}

func (s *Service) EnsureChildFolder(ctx context.Context, parentID uuid.UUID, name string) (uuid.UUID, error) {
	return s.EnsureChildFolderWithDescription(ctx, parentID, name, nil)
}

func (s *Service) EnsureChildFolderWithDescription(
	ctx context.Context,
	parentID uuid.UUID,
	name string,
	description *string,
) (uuid.UUID, error) {
	normalizedName := names.Normalize(name)
	if err := names.ValidateFolder(normalizedName); err != nil {
		return uuid.Nil, err
	}

	normalizedDescription, err := NormalizeFolderDescription(description)
	if err != nil {
		return uuid.Nil, err
	}

	if s.Native != nil {
		id, found, err := s.nativeChild(ctx, parentID, normalizedName)
		if err != nil {
			return uuid.Nil, err
		}
		if found {
			return id, s.Native.EnsureFolder(ctx, id)
		}
		return s.Native.CreatePool(ctx, parentID, normalizedName, normalizedDescription)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)

	q := database.New(tx)
	folderID, created, err := ensureFolderChild(ctx, q, parentID, normalizedName)
	if err != nil {
		return uuid.Nil, err
	}

	if normalizedDescription != nil {
		if err := q.UpdateInventoryFolderDescription(ctx, database.UpdateInventoryFolderDescriptionParams{
			Description: normalizedDescription,
			ID:          folderID,
		}); err != nil {
			return uuid.Nil, err
		}
	}

	if created || normalizedDescription != nil {
		s.notifyTx(ctx, tx, folderID)
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}

	return folderID, nil
}

func (s *Service) FindFolderPath(ctx context.Context, path []string) (uuid.UUID, bool, error) {
	normalizedPath, err := normalizeFolderPath(path)
	if err != nil {
		return uuid.Nil, false, err
	}

	if s.Native != nil {
		id, err := s.nativeRoot(ctx)
		if err != nil {
			return uuid.Nil, false, err
		}
		for _, name := range normalizedPath {
			child, found, err := s.nativeChild(ctx, id, name)
			if err != nil || !found {
				return uuid.Nil, false, err
			}
			id = child
		}
		return id, true, nil
	}
	rows, err := database.New(s.db).GetAllInventoryItems(ctx)
	if err != nil {
		return uuid.Nil, false, err
	}

	rootID := poolmapping.FindManagedRootFolderID(rows)
	if rootID == nil {
		return uuid.Nil, false, nil
	}

	currentID := *rootID
	for _, segment := range normalizedPath {
		nextID, ok := findInventoryChildFolderID(rows, currentID, segment)
		if !ok {
			return uuid.Nil, false, nil
		}
		currentID = nextID
	}

	return currentID, true, nil
}

func findInventoryChildFolderID(
	rows []database.GetAllInventoryItemsRow,
	parentID uuid.UUID,
	name string,
) (uuid.UUID, bool) {
	for _, row := range rows {
		if row.Kind != database.InventoryItemKindFolder || row.ParentID == nil {
			continue
		}
		if *row.ParentID == parentID && row.Name == name {
			return row.ID, true
		}
	}
	return uuid.Nil, false
}

func (s *Service) ChildFolderExists(ctx context.Context, parentID uuid.UUID, name string) (bool, error) {
	name = names.Normalize(name)
	if err := names.ValidateFolder(name); err != nil {
		return false, err
	}

	if s.Native != nil {
		_, found, err := s.nativeChild(ctx, parentID, name)
		return found, err
	}
	_, err := database.New(s.db).GetChildFolderByName(ctx, database.GetChildFolderByNameParams{
		ParentID: &parentID,
		Name:     name,
	})
	if err == nil {
		return true, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return false, err
}

func (s *Service) ResolveFolderPlacement(ctx context.Context, id uuid.UUID) (FolderPlacement, error) {
	if s.Native != nil {
		item, err := s.Native.Resolve(ctx, id)
		if err != nil {
			return FolderPlacement{}, err
		}
		if item.Kind != database.InventoryItemKindFolder {
			return FolderPlacement{}, ErrInventoryTargetNotFolder
		}
		return FolderPlacement{FolderID: id, PoolID: item.PoolID}, nil
	}
	binding, err := s.FolderPoolBinding(ctx, id)
	if err != nil {
		return FolderPlacement{}, err
	}
	return FolderPlacement{FolderID: id, PoolID: binding.EffectivePoolID}, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s *Service) nativeRoot(ctx context.Context) (uuid.UUID, error) {
	snapshot, err := s.Native.List(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, item := range snapshot.Items {
		if item.Path == "/" {
			return item.ID, nil
		}
	}
	return uuid.Nil, ErrInventoryFolderNotFound
}

func (s *Service) nativeChild(ctx context.Context, parent uuid.UUID, name string) (uuid.UUID, bool, error) {
	snapshot, err := s.Native.List(ctx)
	if err != nil {
		return uuid.Nil, false, err
	}
	for _, item := range snapshot.Items {
		if item.Kind == database.InventoryItemKindFolder && item.ParentID != nil && *item.ParentID == parent && item.Name == name {
			return item.ID, true, nil
		}
	}
	return uuid.Nil, false, nil
}
