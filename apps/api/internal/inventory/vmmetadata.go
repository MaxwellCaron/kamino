package inventory

import (
	"context"

	"github.com/google/uuid"
)

func (s *Service) NotifyInventoryChanged(ctx context.Context, itemID uuid.UUID) {
	s.notify(ctx, nil, &itemID)
}

// NotifyInventoryTreeChanged broadcasts a tree-level inventory change without
// targeting a specific item.
func (s *Service) NotifyInventoryTreeChanged(ctx context.Context) {
	s.notify(ctx, nil)
}
