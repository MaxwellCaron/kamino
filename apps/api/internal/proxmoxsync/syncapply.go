package proxmoxsync

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

type SyncSelection struct {
	AddIDs    []string `json:"add_ids"`
	RemoveIDs []string `json:"remove_ids"`
	UpdateIDs []string `json:"update_ids"`
}

type SyncApplyResult struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"` // "success" | "error" | "skipped"
	Error  string `json:"error,omitempty"`
}

func skippedSyncResult(id string, kind SyncChangeKind, reason string) SyncApplyResult {
	return SyncApplyResult{ID: id, Kind: string(kind), Status: "skipped", Error: reason}
}

func firstBlockerMessage(blockers []string) string {
	if len(blockers) == 0 {
		return "blocked"
	}
	return "blocked: " + blockers[0]
}

// ApplySync re-derives the live diff, then applies the selected subset; a row no longer actionable is skipped.
func (s *InventoryImporter) ApplySync(
	ctx context.Context,
	sel SyncSelection,
) ([]SyncApplyResult, error) {
	diff, err := s.Plan(ctx)
	if err != nil {
		return nil, fmt.Errorf("re-deriving live diff: %w", err)
	}
	return s.applySyncDiff(ctx, diff, sel), nil
}

// SyncAll applies every change in the current drift plan, matching the admin
// page's Sync All action. Non-actionable changes are reported and skipped.
func (s *InventoryImporter) SyncAll(ctx context.Context) error {
	log.Println("Starting Proxmox Sync All")

	diff, err := s.Plan(ctx)
	if err != nil {
		return fmt.Errorf("planning Proxmox Sync All: %w", err)
	}
	if diff.Warning != "" {
		log.Printf("Proxmox Sync All warning: %s", diff.Warning)
	}

	var selection SyncSelection
	for _, change := range diff.Adds {
		selection.AddIDs = append(selection.AddIDs, change.ID)
	}
	for _, change := range diff.Updates {
		selection.UpdateIDs = append(selection.UpdateIDs, change.ID)
	}
	for _, change := range diff.Removes {
		selection.RemoveIDs = append(selection.RemoveIDs, change.ID)
	}
	results := s.applySyncDiff(ctx, diff, selection)
	var failures []error
	for _, result := range results {
		switch result.Status {
		case "error":
			failures = append(failures, fmt.Errorf("%s %s: %s", result.Kind, result.ID, result.Error))
		case "skipped":
			log.Printf("Proxmox sync skipped %s: %s", result.ID, result.Error)
		}
	}
	if diff.incomplete {
		failures = append(failures, errors.New("incomplete Proxmox guest observation"))
	}
	if len(diff.unchanged) > 0 {
		err := database.New(s.db).TouchPresentGuests(ctx, database.TouchPresentGuestsParams{ItemIds: diff.unchanged, ObservedAt: observedTime(diff.observedAt)})
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func (s *InventoryImporter) applySyncDiff(ctx context.Context, diff SyncDiff, sel SyncSelection) []SyncApplyResult {
	var results []SyncApplyResult
	importFailed := diff.incomplete
	for _, bucket := range []struct {
		kind    SyncChangeKind
		ids     []string
		changes []SyncChange
	}{
		{SyncChangeAdd, sel.AddIDs, diff.Adds}, {SyncChangeUpdate, sel.UpdateIDs, diff.Updates}, {SyncChangeRemove, sel.RemoveIDs, diff.Removes},
	} {
		byID := indexChanges(bucket.changes)
		for _, id := range bucket.ids {
			change, ok := byID[id]
			if !ok {
				results = append(results, skippedSyncResult(id, bucket.kind, "no longer present in live diff"))
				continue
			}
			var result SyncApplyResult
			switch {
			case change.Kind == SyncChangeRemove && importFailed:
				result = skippedSyncResult(id, change.Kind, "import failures require reconciliation first")
			case change.Kind == SyncChangeRemove:
				result = s.applyRemove(ctx, database.New(s.db), change, diff.observedAt)
			case !change.Actionable:
				result = skippedSyncResult(id, change.Kind, firstBlockerMessage(change.Blockers))
				if change.ItemID != uuid.Nil && change.observationStatus == "conflict" {
					err := s.recordConflict(ctx, change, diff.observedAt)
					if err != nil {
						result.Status = "error"
						result.Error = err.Error()
					}
				}
			default:
				_, err := s.persistObservation(ctx, change.observation, uuid.Nil, change.ItemID, diff.observedAt, scanGuest)
				result = SyncApplyResult{ID: id, Kind: string(change.Kind), Status: "success"}
				if err != nil {
					result.Status = "error"
					result.Error = err.Error()
				}
			}
			if result.Status == "error" {
				importFailed = true
			}
			results = append(results, result)
		}
	}
	return results
}

func (s *InventoryImporter) recordConflict(ctx context.Context, change SyncChange, at time.Time) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	current, err := q.GetProxmoxVMByInventoryItemIDForUpdate(ctx, change.ItemID)
	if err != nil {
		return err
	}
	n, err := q.RecordGuestObservationStatus(ctx, database.RecordGuestObservationStatusParams{
		ItemID: change.ItemID, Node: change.previousNode, Vmid: int32(change.VMID), Status: "conflict", CheckedAt: observedTime(at),
	})
	if err != nil {
		return err
	}
	if n > 0 && current.ObservationStatus != "conflict" {
		if err := s.notifier.Notify(ctx, tx, inventory.Event{Scope: "tree", ItemID: &change.ItemID}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *InventoryImporter) applyRemove(
	ctx context.Context,
	q *database.Queries,
	change SyncChange,
	at time.Time,
) SyncApplyResult {
	result := SyncApplyResult{ID: change.ID, Kind: string(SyncChangeRemove)}

	if change.ItemID == uuid.Nil {
		result.Status = "skipped"
		result.Error = "missing inventory item ID"
		return result
	}

	// An earlier add may have reconciled a node migration onto this same item.
	current, err := q.GetProxmoxVMByInventoryItemID(ctx, change.ItemID)
	if err != nil {
		result.Status = "skipped"
		result.Error = fmt.Sprintf("cannot revalidate inventory mapping: %v", err)
		return result
	}
	if current.Node != change.Node || int(current.Vmid) != change.VMID {
		return skippedSyncResult(change.ID, SyncChangeRemove, "inventory mapping changed since the diff")
	}
	// Absence from a cluster listing alone is insufficient evidence for deletion.
	checkCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	_, configErr := s.client.GetVMConfig(checkCtx, proxmox.GuestType(current.GuestType), current.Node, int(current.Vmid))
	if configErr == nil {
		return skippedSyncResult(change.ID, SyncChangeRemove, "guest config still exists in Proxmox")
	}
	if !proxmox.IsMissingGuestConfig(configErr, proxmox.GuestType(current.GuestType), current.Node, int(current.Vmid)) {
		return skippedSyncResult(change.ID, SyncChangeRemove, fmt.Sprintf("cannot confirm guest is absent; inventory preserved: %v", configErr))
	}

	exists, err := s.client.ClusterHasVMID(checkCtx, int(current.Vmid))
	if err != nil {
		return skippedSyncResult(change.ID, SyncChangeRemove, fmt.Sprintf("cannot confirm cluster-wide absence: %v", err))
	}
	if exists {
		return skippedSyncResult(change.ID, SyncChangeRemove, "VMID is still present in the cluster; inventory preserved")
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		result.Status = "error"
		result.Error = fmt.Sprintf("beginning inventory removal: %v", err)
		return result
	}
	defer tx.Rollback(ctx)
	q = database.New(tx)
	locked, err := q.GetProxmoxVMByInventoryItemIDForUpdate(ctx, change.ItemID)
	if err != nil || locked.Node != current.Node || locked.Vmid != current.Vmid || locked.UpstreamUuid != current.UpstreamUuid || locked.GuestType != current.GuestType {
		return skippedSyncResult(change.ID, SyncChangeRemove, "inventory mapping changed or could not be locked; inventory preserved")
	}

	mappings, err := q.ListVMObservationsByVMID(ctx, current.Vmid)
	if err != nil || len(mappings) != 1 || mappings[0].LastCheckedAt.Valid && mappings[0].LastCheckedAt.Time.After(at) {
		return skippedSyncResult(change.ID, change.Kind, "inventory observation changed")
	}
	pending, err := q.HasGuestProvisioningOperation(ctx, current.Vmid)
	if err != nil || pending {
		return skippedSyncResult(change.ID, change.Kind, "cannot confirm that the guest is free of provisioning operations")
	}
	blockers, err := observationBlockers(ctx, q, change.ItemID)
	if err != nil {
		result.Status = "error"
		result.Error = err.Error()
		return result
	}
	if len(blockers) > 0 {
		_, err = q.RecordGuestObservationStatus(ctx, database.RecordGuestObservationStatusParams{ItemID: change.ItemID, Node: current.Node, Vmid: current.Vmid, Status: "missing", CheckedAt: observedTime(at)})
	} else if !change.Actionable {
		return skippedSyncResult(change.ID, change.Kind, "removal was not explicitly selected as actionable")
	} else {
		err = q.DeleteInventoryItem(ctx, change.ItemID)
	}
	if err != nil {
		result.Status = "error"
		result.Error = err.Error()
		return result
	}
	if len(blockers) == 0 || locked.ObservationStatus != "missing" {
		if err = s.notifier.Notify(ctx, tx, inventory.Event{Scope: "tree", ItemID: &change.ItemID}); err != nil {
			result.Status = "error"
			result.Error = err.Error()
			return result
		}
	}

	if err := tx.Commit(ctx); err != nil {
		result.Status = "error"
		result.Error = fmt.Sprintf("committing inventory removal: %v", err)
		return result
	}
	if len(blockers) > 0 {
		return skippedSyncResult(change.ID, change.Kind, "marked missing; retained for "+blockers[0])
	}
	result.Status = "success"
	return result
}

func indexChanges(changes []SyncChange) map[string]SyncChange {
	m := make(map[string]SyncChange, len(changes))
	for _, c := range changes {
		m[c.ID] = c
	}
	return m
}
