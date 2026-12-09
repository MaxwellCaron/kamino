package proxmoxsync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/actionbatch"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

type SyncChangeKind string

const (
	SyncChangeAdd    SyncChangeKind = "add"
	SyncChangeRemove SyncChangeKind = "remove"
	SyncChangeUpdate SyncChangeKind = "update"
)

type SyncFieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

type SyncChange struct {
	ID         string            `json:"id"` // stable key: "node/vmid"
	Kind       SyncChangeKind    `json:"kind"`
	Node       string            `json:"node"`
	VMID       int               `json:"vmid"`
	Name       string            `json:"name"`
	IsTemplate bool              `json:"is_template"`
	GuestType  string            `json:"guest_type"`
	Actionable bool              `json:"actionable"`
	Fields     []SyncFieldChange `json:"fields,omitempty"`
	Blockers   []string          `json:"blockers,omitempty"`

	StoredStatus      string     `json:"observation_status,omitempty"`
	LastSeenAt        *time.Time `json:"last_seen_at,omitempty"`
	observation       guestObservation
	observationStatus string
	previousNode      string
	ItemID            uuid.UUID  `json:"-"`
	ParentID          *uuid.UUID `json:"-"`
	Pool              string     `json:"-"` // Proxmox pool name, for add placement
}

type SyncDiff struct {
	observedAt     time.Time
	unchanged      []uuid.UUID
	incomplete     bool
	Adds           []SyncChange `json:"adds"`
	Removes        []SyncChange `json:"removes"`
	Updates        []SyncChange `json:"updates"`
	ProxmoxVMCount int          `json:"proxmox_vm_count"`
	Warning        string       `json:"warning,omitempty"`
}

type guestObservation struct {
	proxmox.VM
	summary *proxmox.VMConfigSummary
	err     error
}

func (obs guestObservation) matchesGuest(id uuid.UUID, guestType, node, status string) bool {
	if guestType != obs.Type || id != obs.summary.UpstreamUUID {
		return false
	}
	// Older containers only expose a VMID. After a move or a confirmed absence, its reuse is ambiguous.
	return guestType != "lxc" || obs.summary.HasContainerUID || node == obs.Node && status == "present"
}

func (s *InventoryImporter) readGuest(ctx context.Context, vm proxmox.VM) guestObservation {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	summary, err := s.client.GetVMConfigSummary(ctx, proxmox.GuestType(vm.Type), vm.Node, vm.VMID)
	return guestObservation{vm, summary, err}
}

func fieldValue[T any](v *T) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(*v)
}

func configChanges(obs guestObservation, row database.GetAllInventoryItemsRow) []SyncFieldChange {
	var fields []SyncFieldChange
	add := func(name, from, to string) {
		if from != to {
			fields = append(fields, SyncFieldChange{Field: name, From: from, To: to})
		}
	}
	add("node", *row.Node, obs.Node)
	add("name", row.Name, obs.summary.Name)
	add("template", fieldValue(row.IsTemplate), fmt.Sprint(obs.summary.IsTemplate))
	add("pool", fieldValue(row.ObservedPoolID), obs.Pool)
	add("CPU", fieldValue(row.CpuCount), fmt.Sprint(obs.summary.CPUCount))
	add("memory (MiB)", fieldValue(row.MemoryMb), fmt.Sprint(obs.summary.MemoryMB))
	if obs.summary.DiskGB != nil {
		add("disk (GiB)", fieldValue(row.DiskGb), fieldValue(obs.summary.DiskGB))
	}
	add("notes", fieldValue(row.Notes), obs.summary.Notes)
	add("status", fieldValue(row.ObservationStatus), "present")
	return fields
}

func computeSyncDiff(vms []guestObservation, rows []database.GetAllInventoryItemsRow,
	blockersFn func(uuid.UUID) ([]string, error)) (SyncDiff, error) {
	dbByVMID := make(map[int]database.GetAllInventoryItemsRow)
	for _, row := range rows {
		if row.Vmid == nil || row.Node == nil {
			continue
		}
		id := int(*row.Vmid)
		if _, ok := dbByVMID[id]; ok {
			return SyncDiff{}, fmt.Errorf("VMID %d has multiple inventory mappings; manual review required", id)
		}
		dbByVMID[id] = row
	}
	diff := SyncDiff{ProxmoxVMCount: len(vms)}
	if len(vms) == 0 && len(dbByVMID) > 0 {
		diff.Warning = "Proxmox returned zero VMs. This may indicate a connectivity problem. Removals are suppressed until Proxmox reports live inventory."
		return diff, nil
	}
	seen := make(map[int]bool, len(vms))
	for _, obs := range vms {
		if seen[obs.VMID] {
			return SyncDiff{}, fmt.Errorf("VMID %d was listed more than once; retry when placement stabilizes", obs.VMID)
		}
		seen[obs.VMID] = true
		row, exists := dbByVMID[obs.VMID]
		change := SyncChange{ID: syncVMKey(obs.Node, obs.VMID), Node: obs.Node, VMID: obs.VMID, GuestType: obs.Type, Name: obs.Name,
			IsTemplate: obs.IsTemplate(), Pool: obs.Pool, observation: obs, Actionable: true, Kind: SyncChangeAdd}
		if exists {
			change.Kind = SyncChangeUpdate
			change.ItemID = row.ID
			change.ParentID = row.ParentID
			change.previousNode = *row.Node
			change.StoredStatus = fieldValue(row.ObservationStatus)
			if row.LastSeenAt.Valid {
				change.LastSeenAt = &row.LastSeenAt.Time
			}
		}
		switch {
		case obs.err != nil:
			change.Actionable = false
			change.Blockers = []string{obs.err.Error()}
			if errors.Is(obs.err, proxmox.ErrVMIdentityInvalid) || errors.Is(obs.err, proxmox.ErrVMIdentityNotConfigured) {
				change.observationStatus = "conflict"
			} else {
				diff.incomplete = true
				diff.Warning = "Some guest configurations could not be read. Missing guests will be preserved."
			}
		case !exists:
			change.Name = obs.summary.Name
			change.IsTemplate = obs.summary.IsTemplate
		case row.UpstreamUuid == nil || !obs.matchesGuest(*row.UpstreamUuid, fieldValue(row.GuestType), *row.Node, fieldValue(row.ObservationStatus)):
			change.Actionable = false
			change.Blockers = []string{"Guest identity changed or cannot be verified. Review the inventory binding."}
			change.observationStatus = "conflict"
		default:
			change.Name = obs.summary.Name
			change.IsTemplate = obs.summary.IsTemplate
			change.Fields = configChanges(obs, row)
			if len(change.Fields) == 0 {
				diff.unchanged = append(diff.unchanged, row.ID)
				continue
			}
		}
		if change.Kind == SyncChangeAdd {
			diff.Adds = append(diff.Adds, change)
		} else {
			diff.Updates = append(diff.Updates, change)
		}
	}
	for vmid, row := range dbByVMID {
		if seen[vmid] {
			continue
		}
		blockers, err := blockersFn(row.ID)
		if err != nil {
			return SyncDiff{}, err
		}
		if diff.incomplete {
			blockers = append(blockers, "Guest configuration scan was incomplete")
		}
		change := SyncChange{ID: syncVMKey(*row.Node, vmid), Kind: SyncChangeRemove, Node: *row.Node, VMID: vmid, GuestType: fieldValue(row.GuestType),
			Name: row.Name, IsTemplate: row.IsTemplate != nil && *row.IsTemplate, ItemID: row.ID, ParentID: row.ParentID,
			Blockers: blockers, Actionable: len(blockers) == 0, previousNode: *row.Node, StoredStatus: fieldValue(row.ObservationStatus)}
		if row.LastSeenAt.Valid {
			change.LastSeenAt = &row.LastSeenAt.Time
		}
		diff.Removes = append(diff.Removes, change)
	}
	return diff, nil
}

func observationBlockers(ctx context.Context, q *database.Queries, id uuid.UUID) ([]string, error) {
	dependencies, err := q.ListInventoryDeletionBlockersInSubtree(ctx, id)
	if err != nil {
		return nil, err
	}
	blockers, err := q.ListGuestObservationReferences(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, d := range dependencies {
		blockers = append(blockers, d.BlockerType+": "+d.BlockerName)
	}
	return blockers, nil
}

// sortSyncChanges orders a diff bucket deterministically by its stable "node/vmid" ID.
func sortSyncChanges(changes []SyncChange) {
	sort.SliceStable(changes, func(i, j int) bool {
		return changes[i].ID < changes[j].ID
	})
}

// Plan fetches live Proxmox and DB state, then computes the drift diff. It performs no writes.
func (s *InventoryImporter) Plan(ctx context.Context) (SyncDiff, error) {
	at := time.Now()
	vms, err := s.client.GetVMs(ctx)
	if err != nil {
		return SyncDiff{}, fmt.Errorf("fetching Proxmox VMs: %w", err)
	}

	q := database.New(s.db)
	rows, err := q.GetAllInventoryItems(ctx)
	if err != nil {
		return SyncDiff{}, fmt.Errorf("loading inventory items: %w", err)
	}

	reserved, err := q.ListProvisioningGuestIDs(ctx)
	if err != nil {
		return SyncDiff{}, err
	}
	pending := make(map[int]bool, len(reserved))
	for _, id := range reserved {
		pending[int(id)] = true
	}
	count := len(vms)
	vms = slices.DeleteFunc(vms, func(vm proxmox.VM) bool { return pending[vm.VMID] })
	rows = slices.DeleteFunc(rows, func(row database.GetAllInventoryItemsRow) bool { return row.Vmid != nil && pending[int(*row.Vmid)] })
	observations := make([]guestObservation, len(vms))
	actionbatch.RunBoundedActions(ctx, 4, vms, func(ctx context.Context, i int, vm proxmox.VM) error {
		observations[i] = s.readGuest(ctx, vm)
		return nil
	})
	if err := ctx.Err(); err != nil {
		return SyncDiff{}, err
	}
	diff, err := computeSyncDiff(observations, rows, func(id uuid.UUID) ([]string, error) { return observationBlockers(ctx, q, id) })
	diff.observedAt = at
	diff.ProxmoxVMCount = count

	if err != nil {
		return SyncDiff{}, err
	}

	sortSyncChanges(diff.Adds)
	sortSyncChanges(diff.Removes)
	sortSyncChanges(diff.Updates)

	diff.Adds = nonNilSyncChanges(diff.Adds)
	diff.Removes = nonNilSyncChanges(diff.Removes)
	diff.Updates = nonNilSyncChanges(diff.Updates)
	return diff, nil
}

// nonNilSyncChanges ensures a diff bucket serializes as `[]`, not `null`, when empty.
func nonNilSyncChanges(changes []SyncChange) []SyncChange {
	if changes == nil {
		return []SyncChange{}
	}
	return changes
}

func syncVMKey(node string, vmid int) string {
	return fmt.Sprintf("%s/%d", node, vmid)
}
