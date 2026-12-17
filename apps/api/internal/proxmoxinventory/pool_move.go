package proxmoxinventory

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PoolMoveError explains why Kamino refused or could not finish a pool move.
type PoolMoveError struct {
	Forbidden bool
	Message   string
}

func (e *PoolMoveError) Error() string { return e.Message }

const maxPoolDepth = 3

type poolMoveStep struct {
	from, to, comment string
	members           map[string][]string
	rules             []proxmox.AccessRule
}

// MovePool recreates a pool subtree under dest because Proxmox cannot rename pools.
// Kamino references keep their IDs, and the old pools are deleted last.
func (s *Service) MovePool(ctx context.Context, id, destID uuid.UUID) (string, error) {
	s.moving.Lock()
	defer s.moving.Unlock()
	snap, err := s.List(ctx)
	if err != nil {
		return "", err
	}
	item, err := snap.Item(id)
	if err != nil {
		return "", err
	}
	dest, err := snap.Item(destID)
	if err != nil {
		return "", err
	}
	if item.Kind != database.InventoryItemKindFolder || item.PoolID == "" {
		return "", &PoolMoveError{Message: "only Proxmox pools can be moved"}
	}
	to, err := PoolPath(dest, path.Base(item.PoolID))
	if err != nil {
		return "", &PoolMoveError{Message: "the destination must be a pool"}
	}
	if to == item.PoolID {
		return to, nil
	}
	if dest.PoolID == item.PoolID || strings.HasPrefix(dest.PoolID, item.PoolID+"/") {
		return "", &PoolMoveError{Message: "a pool cannot be moved into itself"}
	}
	steps, err := s.planPoolMove(ctx, item.PoolID, to)
	if err != nil {
		return "", err
	}
	// A disconnected client must not interrupt a half-applied move or its rollback.
	return to, s.applyPoolMove(context.WithoutCancel(ctx), snap, steps)
}

func (s *Service) planPoolMove(ctx context.Context, from, to string) ([]poolMoveStep, error) {
	pools, err := s.px.GetPools(ctx)
	if err != nil {
		return nil, err
	}
	existing := map[string]bool{}
	var steps []poolMoveStep
	for _, p := range pools {
		existing[p.PoolID] = true
		if p.PoolID == from || strings.HasPrefix(p.PoolID, from+"/") {
			steps = append(steps, poolMoveStep{from: p.PoolID, to: to + strings.TrimPrefix(p.PoolID, from), comment: p.Comment, members: map[string][]string{}})
		}
	}
	if len(steps) == 0 {
		return nil, pgx.ErrNoRows
	}
	sort.Slice(steps, func(i, j int) bool {
		di, dj := strings.Count(steps[i].from, "/"), strings.Count(steps[j].from, "/")
		return di < dj || (di == dj && steps[i].from < steps[j].from)
	})
	rules, err := s.px.ACLRules(ctx)
	if err != nil {
		return nil, err
	}
	limits := map[string]int32{}
	if s.db != nil {
		refs, err := database.New(s.db).ListPoolReferences(ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range refs {
			if r.VmLimit != nil {
				limits[r.PoolPath] = *r.VmLimit
			}
		}
	}
	for i := range steps {
		st := &steps[i]
		if existing[st.to] {
			return nil, &PoolMoveError{Message: fmt.Sprintf("a pool named %s already exists", st.to)}
		}
		if strings.Count(st.to, "/") >= maxPoolDepth {
			return nil, &PoolMoveError{Message: fmt.Sprintf("Proxmox allows at most %d nested pool levels", maxPoolDepth)}
		}
		// Deleting a pool deletes its ACLs, and Proxmox hides ACLs on paths without Permissions.Modify.
		for _, p := range []string{"/pool/" + st.from, "/pool/" + st.to} {
			perms, err := s.px.EffectivePermissions(ctx, p)
			if err != nil {
				return nil, err
			}
			_, allocate := perms[p]["Pool.Allocate"]
			_, modify := perms[p]["Permissions.Modify"]
			if !allocate || !modify {
				return nil, &PoolMoveError{Forbidden: true, Message: fmt.Sprintf("moving pools requires Pool.Allocate and Permissions.Modify on %s", p)}
			}
		}
		members, err := s.px.PoolMembers(ctx, st.from)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			switch m.Type {
			case "qemu", "lxc":
				st.members["vms"] = append(st.members["vms"], strconv.Itoa(m.VMID))
			case "storage":
				st.members["storage"] = append(st.members["storage"], m.Storage)
			case "network":
				st.members["network"] = append(st.members["network"], m.Network)
			default:
				return nil, &PoolMoveError{Message: fmt.Sprintf("pool %s contains an unsupported %s member", st.from, m.Type)}
			}
		}
		for _, r := range rules {
			if r.Path != "/pool/"+st.from {
				continue
			}
			if r.Type != "user" && r.Type != "group" {
				return nil, &PoolMoveError{Message: fmt.Sprintf("remove the API token permission for %s on %s before moving it", r.Subject, st.from)}
			}
			st.rules = append(st.rules, r)
		}
		guests := int32(len(st.members["vms"]))
		if limit := movedVMLimit(limits, from, to, st.to); limit > 0 && guests > limit && limit != movedVMLimit(limits, from, from, st.from) {
			return nil, &PoolMoveError{Message: fmt.Sprintf("pool %s holds %d guests, above the %d guest limit at the destination", st.from, guests, limit)}
		}
	}
	return steps, nil
}

// movedVMLimit resolves the nearest quota for pool after the from subtree is renamed to to.
func movedVMLimit(limits map[string]int32, from, to, pool string) int32 {
	for p := pool; ; p = parentPool(p) {
		key := p
		if p == to || strings.HasPrefix(p, to+"/") {
			key = from + strings.TrimPrefix(p, to)
		}
		if limit, ok := limits[key]; ok {
			return limit
		}
		if p == "" {
			return 0
		}
	}
}

func parentPool(pool string) string {
	if i := strings.LastIndex(pool, "/"); i >= 0 {
		return pool[:i]
	}
	return ""
}

func (s *Service) applyPoolMove(ctx context.Context, snap *Snapshot, steps []poolMoveStep) error {
	defer s.Invalidate()
	var undo []func() error
	fail := func(err error) error {
		for i := len(undo) - 1; i >= 0; i-- {
			if undoErr := undo[i](); undoErr != nil {
				return fmt.Errorf("%w (restoring the original pools also failed: %v)", err, undoErr)
			}
		}
		return err
	}
	for _, st := range steps {
		var comment *string
		if st.comment != "" {
			comment = &st.comment
		}
		if err := s.px.CreatePool(ctx, st.to, comment); err != nil {
			return fail(err)
		}
		undo = append(undo, func() error { return s.px.DeletePool(ctx, st.to) })
		for _, r := range st.rules {
			if err := s.px.SetAccessRole(ctx, "/pool/"+st.to, r.Type, r.Subject, r.Role, r.Propagate != 0, false); err != nil {
				return fail(err)
			}
		}
		for _, kind := range []string{"vms", "storage", "network"} {
			ids := st.members[kind]
			if len(ids) == 0 {
				continue
			}
			if err := s.px.UpdatePoolMembers(ctx, st.to, kind, ids, false); err != nil {
				return fail(err)
			}
			if kind == "vms" {
				undo = append(undo, func() error { return s.px.UpdatePoolMembers(ctx, st.from, kind, ids, false) })
				continue
			}
			// Storage and network members may belong to several pools, so the old pool must release them.
			undo = append(undo, func() error { return s.px.UpdatePoolMembers(ctx, st.to, kind, ids, true) })
			if err := s.px.UpdatePoolMembers(ctx, st.from, kind, ids, true); err != nil {
				return fail(err)
			}
			undo = append(undo, func() error { return s.px.UpdatePoolMembers(ctx, st.from, kind, ids, false) })
		}
	}
	if err := s.movePoolReferences(ctx, snap, steps); err != nil {
		return fail(err)
	}
	for i := len(steps) - 1; i >= 0; i-- {
		if err := s.px.DeletePool(ctx, steps[i].from); err != nil {
			return &PoolMoveError{Message: fmt.Sprintf("moved to %s, but Proxmox kept the old pool %s: %v", steps[0].to, steps[i].from, err)}
		}
	}
	return nil
}

func (s *Service) movePoolReferences(ctx context.Context, snap *Snapshot, steps []poolMoveStep) error {
	if s.db == nil {
		return nil
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	paths := make([]string, len(steps))
	for i, st := range steps {
		paths[i] = st.to
	}
	// Proxmox just created these paths, so any reference still bound to them is left over from a deleted pool.
	if err := q.DeletePoolReferencesAtPaths(ctx, paths); err != nil {
		return err
	}
	if err := q.MovePoolReferences(ctx, database.MovePoolReferencesParams{OldPath: steps[0].from, NewPath: steps[0].to}); err != nil {
		return err
	}
	for _, st := range steps {
		if _, err := q.EnsurePoolReference(ctx, database.EnsurePoolReferenceParams{ID: snap.poolID(st.from), Name: path.Base(st.to), PoolPath: st.to}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
