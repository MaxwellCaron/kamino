package inventory

import (
	"context"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/names"
	"github.com/google/uuid"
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

func (s *Service) EnsureFolderPath(ctx context.Context, path []string) (uuid.UUID, error) {
	return s.EnsureFolderPathWithDescription(ctx, path, nil)
}

func (s *Service) EnsureFolderPathWithDescription(ctx context.Context, path []string, description *string) (uuid.UUID, error) {
	current, err := s.rootFolder(ctx)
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

	id, found, err := s.childFolder(ctx, parentID, normalizedName)
	if err != nil {
		return uuid.Nil, err
	}
	if found {
		return id, s.Resources.EnsureFolder(ctx, id)
	}
	return s.Resources.CreatePool(ctx, parentID, normalizedName, normalizedDescription)
}

func (s *Service) FindFolderPath(ctx context.Context, path []string) (uuid.UUID, bool, error) {
	normalizedPath, err := normalizeFolderPath(path)
	if err != nil {
		return uuid.Nil, false, err
	}

	id, err := s.rootFolder(ctx)
	if err != nil {
		return uuid.Nil, false, err
	}
	for _, name := range normalizedPath {
		child, found, err := s.childFolder(ctx, id, name)
		if err != nil || !found {
			return uuid.Nil, false, err
		}
		id = child
	}
	return id, true, nil
}

func (s *Service) ChildFolderExists(ctx context.Context, parentID uuid.UUID, name string) (bool, error) {
	name = names.Normalize(name)
	if err := names.ValidateFolder(name); err != nil {
		return false, err
	}

	_, found, err := s.childFolder(ctx, parentID, name)
	return found, err
}

func (s *Service) ResolveFolderPlacement(ctx context.Context, id uuid.UUID) (FolderPlacement, error) {
	item, err := s.Resources.Resolve(ctx, id)
	if err != nil {
		return FolderPlacement{}, err
	}
	if item.Kind != database.InventoryItemKindFolder {
		return FolderPlacement{}, ErrInventoryTargetNotFolder
	}
	return FolderPlacement{FolderID: id, PoolID: item.PoolID}, nil
}

func (s *Service) rootFolder(ctx context.Context) (uuid.UUID, error) {
	snapshot, err := s.Resources.List(ctx)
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

func (s *Service) childFolder(ctx context.Context, parent uuid.UUID, name string) (uuid.UUID, bool, error) {
	snapshot, err := s.Resources.List(ctx)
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
