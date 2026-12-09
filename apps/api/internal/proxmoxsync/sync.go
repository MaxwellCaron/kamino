package proxmoxsync

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/inventory/poolmapping"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// InventoryImporter syncs Proxmox pools and VMs into the inventory database.
type InventoryImporter struct {
	db       *pgxpool.Pool
	client   *proxmox.Client
	notifier *inventory.Notifier
}

const (
	singleVMSyncTimeout      = 15 * time.Second
	singleVMSyncPollInterval = 1 * time.Second
)

func NewInventoryImporter(db *pgxpool.Pool, client *proxmox.Client) *InventoryImporter {
	return &InventoryImporter{db: db, client: client, notifier: inventory.NewNotifier(db)}
}

// SyncVM waits for a specific VM config to become available in Proxmox, then
// persists its current metadata into the inventory database.
func (s *InventoryImporter) SyncVM(
	ctx context.Context,
	parentID uuid.UUID,
	node string,
	vmid int,
	gt proxmox.GuestType,
	expectedUUID uuid.UUID,
) (uuid.UUID, error) {
	syncCtx, cancel := context.WithTimeout(ctx, singleVMSyncTimeout)
	defer cancel()

	at := time.Now()
	summary, err := s.waitForVMConfigSummary(syncCtx, gt, node, vmid)
	if err != nil {
		return uuid.Nil, err
	}

	if summary.UpstreamUUID != expectedUUID {
		return uuid.Nil, fmt.Errorf("VM %d has a different identity from the provisioned guest", vmid)
	}
	guests, err := s.client.GetVMs(syncCtx)
	if err != nil {
		return uuid.Nil, err
	}
	for _, guest := range guests {
		if guest.VMID == vmid && guest.Node == node && guest.Type == string(gt) {
			return s.persistObservation(syncCtx, guestObservation{VM: guest, summary: summary}, parentID, uuid.Nil, at, provisionGuest)
		}
	}
	return uuid.Nil, fmt.Errorf("provisioned guest %d is not visible on %s", vmid, node)
}

func ensureRootFolder(ctx context.Context, q *database.Queries) (uuid.UUID, error) {
	rows, err := q.GetAllInventoryItems(ctx)
	if err != nil {
		return uuid.Nil, err
	}

	if rootID := poolmapping.FindManagedRootFolderID(rows); rootID != nil {
		return *rootID, nil
	}

	id, err := q.CreateRootFolder(ctx, poolmapping.RootFolderName)
	if err != nil {
		return uuid.Nil, err
	}

	if err := q.UpdateInventoryFolderDescription(ctx, database.UpdateInventoryFolderDescriptionParams{
		Description: new(poolmapping.RootFolderDescription),
		ID:          id,
	}); err != nil {
		return uuid.Nil, err
	}

	return id, nil
}

// RefreshVM reads the provider after a command, retaining the original inventory identity and ACL parent.
func (s *InventoryImporter) RefreshVM(ctx context.Context, itemID uuid.UUID) error {
	at := time.Now()
	q := database.New(s.db)
	stored, err := q.GetProxmoxVMByInventoryItemID(ctx, itemID)
	if err != nil {
		return err
	}
	vms, err := s.client.GetVMs(ctx)
	if err != nil {
		return err
	}
	for _, vm := range vms {
		if vm.VMID != int(stored.Vmid) {
			continue
		}
		obs := s.readGuest(ctx, vm)
		if obs.err != nil {
			return obs.err
		}
		_, err := s.persistObservation(ctx, obs, uuid.Nil, itemID, at, refreshGuest)
		return err
	}
	return fmt.Errorf("guest %d was not visible in Proxmox", stored.Vmid)
}

func observedTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

type observationPurpose int

const (
	scanGuest observationPurpose = iota
	provisionGuest
	refreshGuest
)

func (s *InventoryImporter) persistObservation(ctx context.Context, obs guestObservation, parentID, expectedID uuid.UUID, at time.Time, purpose observationPurpose) (uuid.UUID, error) {
	if obs.summary == nil {
		return uuid.Nil, fmt.Errorf("missing guest configuration for %s/%d", obs.Node, obs.VMID)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	if err := q.LockGuestObservation(ctx, int32(obs.VMID)); err != nil {
		return uuid.Nil, err
	}
	if purpose == scanGuest {
		pending, err := q.HasGuestProvisioningOperation(ctx, int32(obs.VMID))
		if err != nil {
			return uuid.Nil, err
		}
		if pending {
			return uuid.Nil, fmt.Errorf("VMID %d has a provisioning operation in progress", obs.VMID)
		}
	}
	rows, err := q.ListVMObservationsByVMID(ctx, int32(obs.VMID))
	if err != nil {
		return uuid.Nil, err
	}
	if len(rows) > 1 {
		return uuid.Nil, fmt.Errorf("VMID %d has ambiguous inventory mappings", obs.VMID)
	}
	var itemID uuid.UUID
	summary := obs.summary
	if len(rows) == 1 {
		stored := rows[0]
		if !obs.matchesGuest(stored.UpstreamUuid, stored.GuestType, stored.Node, stored.ObservationStatus) {
			return uuid.Nil, fmt.Errorf("VMID %d has a different or uncertain identity; inventory item %s was preserved", obs.VMID, stored.InventoryItemID)
		}
		itemID = stored.InventoryItemID
		if expectedID != uuid.Nil && expectedID != itemID {
			return uuid.Nil, fmt.Errorf("inventory mapping changed for VMID %d", obs.VMID)
		}
		if stored.LastCheckedAt.Valid && stored.LastCheckedAt.Time.After(at) {
			return itemID, nil
		}
		disk := summary.DiskGB
		if disk == nil {
			disk = stored.DiskGb
		}
		err = q.UpdateProxmoxVM(ctx, database.UpdateProxmoxVMParams{
			InventoryItemID: itemID, Node: obs.Node, Vmid: int32(obs.VMID), GuestType: obs.Type, UpstreamUuid: summary.UpstreamUUID,
			IsTemplate: summary.IsTemplate, CpuCount: &summary.CPUCount, MemoryMb: &summary.MemoryMB, DiskGb: disk,
		})
		if err == nil && purpose == provisionGuest && parentID != uuid.Nil {
			err = q.UpdateInventoryItemParent(ctx, database.UpdateInventoryItemParentParams{ID: itemID, ParentID: &parentID})
		}
		if err == nil {
			err = q.UpdateInventoryItemName(ctx, database.UpdateInventoryItemNameParams{Name: summary.Name, ID: itemID})
		}
	} else {
		if expectedID != uuid.Nil {
			return uuid.Nil, fmt.Errorf("inventory item %s no longer exists", expectedID)
		}
		if purpose == scanGuest {
			if err = q.EnableProxmoxInventoryImport(ctx); err != nil {
				return uuid.Nil, err
			}
		}
		if parentID == uuid.Nil {
			if obs.Pool != "" {
				parentID, err = q.GetBoundFolderForPool(ctx, &obs.Pool)
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return uuid.Nil, err
				}
			}
			if parentID == uuid.Nil {
				parentID, err = ensureRootFolder(ctx, q)
				if err != nil {
					return uuid.Nil, err
				}
			}
		}
		itemID, err = q.CreateVMItem(ctx, database.CreateVMItemParams{ParentID: &parentID, Name: summary.Name})
		if err == nil {
			err = q.InsertProxmoxVM(ctx, database.InsertProxmoxVMParams{
				InventoryItemID: itemID, Node: obs.Node, Vmid: int32(obs.VMID), GuestType: obs.Type, UpstreamUuid: summary.UpstreamUUID,
				IsTemplate: summary.IsTemplate, CpuCount: &summary.CPUCount, MemoryMb: &summary.MemoryMB, DiskGb: summary.DiskGB,
			})
		}
	}
	if err != nil {
		return uuid.Nil, err
	}
	if err = applyImportedVMNotes(ctx, q, itemID, summary.Notes); err != nil {
		return uuid.Nil, err
	}
	if err = q.RecordPresentGuest(ctx, database.RecordPresentGuestParams{
		ItemID: itemID, PoolID: obs.Pool, ObservedAt: observedTime(at),
	}); err != nil {
		return uuid.Nil, err
	}

	if err = s.notifier.Notify(ctx, tx, inventory.Event{Scope: "tree", ItemID: &itemID}); err != nil {
		return uuid.Nil, err
	}
	return itemID, tx.Commit(ctx)
}

func (s *InventoryImporter) waitForVMConfigSummary(
	ctx context.Context,
	gt proxmox.GuestType,
	node string,
	vmid int,
) (*proxmox.VMConfigSummary, error) {
	for {
		summary, err := s.client.GetEnsuredVMConfigSummary(ctx, gt, node, vmid)
		if err == nil {
			return summary, nil
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf(
				"waiting for vm %d on node %s config to become available in Proxmox: %w (last config error: %v)",
				vmid,
				node,
				ctx.Err(),
				err,
			)
		case <-time.After(singleVMSyncPollInterval):
		}
	}
}

func applyImportedVMNotes(
	ctx context.Context,
	q *database.Queries,
	itemID uuid.UUID,
	notes string,
) error {
	if err := q.UpdateProxmoxVMNotesByItemID(ctx, database.UpdateProxmoxVMNotesByItemIDParams{
		Notes:           &notes,
		InventoryItemID: itemID,
	}); err != nil {
		return fmt.Errorf("updating imported proxmox_vms notes for item %s: %w", itemID, err)
	}
	return nil
}
