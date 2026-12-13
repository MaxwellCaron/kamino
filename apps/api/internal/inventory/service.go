package inventory

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmoxinventory"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInventoryItemNotFound        = errors.New("inventory item not found")
	ErrInventoryParentNotFound      = errors.New("inventory parent not found")
	ErrInventoryFolderNotFound      = errors.New("inventory folder not found")
	ErrInventoryTargetNotFolder     = errors.New("inventory target must be a folder")
	ErrInventoryItemNotFolder       = errors.New("inventory item is not a folder")
	ErrInventoryInvalidMove         = errors.New("invalid inventory move")
	ErrInventoryReservedFolder      = errors.New("reserved inventory folder cannot be changed")
	ErrInventoryFolderConflict      = errors.New("inventory folder with that name already exists")
	ErrInventoryFolderDepthExceeded = errors.New("folder depth cannot exceed 3 levels below root")
	ErrInventoryInvalidFolderLimit  = errors.New("folder limit must be greater than zero")
	ErrInventoryFolderLimitExceeded = errors.New("folder limit exceeded")
	ErrInventoryItemInUse           = errors.New("inventory item is in use")
	ErrInventoryDescriptionTooLong  = errors.New("folder description must be 256 characters or less")
)

const MaxFolderDescriptionLength = 256

type Service struct {
	Resources *proxmoxinventory.Service
	db        *pgxpool.Pool
	notifier  *Notifier
}

func NewService(db *pgxpool.Pool, notifier *Notifier, resources *proxmoxinventory.Service) *Service {
	return &Service{db: db, notifier: notifier, Resources: resources}
}

func (s *Service) notifyTx(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) {
	s.notify(ctx, tx, &itemID)
}

func (s *Service) notify(ctx context.Context, exec database.DBTX, itemID ...*uuid.UUID) {
	if s.Resources != nil {
		s.Resources.Invalidate()
	}

	if s.notifier == nil {
		return
	}

	target := exec
	if target == nil {
		target = s.db
	}

	event := Event{
		Type:  "inventory.changed",
		Scope: "tree",
	}
	if len(itemID) > 0 {
		event.ItemID = itemID[0]
	}

	if err := s.notifier.Notify(ctx, target, event); err != nil {
		log.Printf("inventory notify failed: %v", err)
	}
}

func NormalizeFolderDescription(description *string) (*string, error) {
	if description == nil {
		return nil, nil
	}
	value := strings.TrimSpace(*description)
	if value == "" {
		return nil, nil
	}
	if len(value) > MaxFolderDescriptionLength {
		return nil, ErrInventoryDescriptionTooLong
	}
	return &value, nil
}
