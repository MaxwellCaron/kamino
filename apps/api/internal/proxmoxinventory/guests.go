package proxmoxinventory

import (
	"context"
	"errors"

	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// Current reads the caller's current placement before a pod mutation.
func (s *Service) Current(ctx context.Context) (*Snapshot, error) {
	if proxmox.SessionCacheKey(ctx) == "" {
		return nil, errors.New("inventory requires an active Proxmox user session")
	}
	return s.load(ctx)
}

// VerifiedGuests resolves only the requested pod resources. Read-only identity
// checks are shared within the caller's short-lived inventory snapshot.
func (s *Service) VerifiedGuests(ctx context.Context, snapshot *Snapshot, ids []uuid.UUID) (map[uuid.UUID]Item, error) {
	found := make([]bool, len(ids))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for i, id := range ids {
		item, err := snapshot.Item(id)
		if err != nil || item.Guest == nil || item.PinnedGuestType != item.Guest.Type ||
			item.UpstreamUUID == uuid.Nil || proxmox.IsVMIDOnlyIdentity(item.Guest.VMID, item.UpstreamUUID) {
			continue
		}
		group.Go(func() error {
			value, err, _ := snapshot.checks.Do(id.String(), func() (any, error) {
				if ok, exists := snapshot.verified.Load(id); exists {
					return ok, nil
				}
				guest := item.Guest
				kind := proxmox.GuestType(guest.Type)
				identity, err := proxmox.VerifyVMIdentity(ctx, s.px, kind, guest.Node, guest.VMID, item.UpstreamUUID)
				switch {
				case err == nil:
					current := identity.IsTemplate == guest.IsTemplate()
					snapshot.verified.Store(id, current)
					return current, nil
				case errors.Is(err, proxmox.ErrVMIdentityMismatch), errors.Is(err, proxmox.ErrVMIdentityInvalid),
					errors.Is(err, proxmox.ErrVMIdentityNotConfigured), proxmox.IsPermissionDenied(err),
					proxmox.IsMissingGuestConfig(err, kind, guest.Node, guest.VMID):
					snapshot.verified.Store(id, false)
					return false, nil
				default:
					return false, err
				}
			})
			if err == nil {
				found[i] = value.(bool)
			}
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	items := make(map[uuid.UUID]Item, len(ids))
	for i, id := range ids {
		if found[i] {
			items[id], _ = snapshot.Item(id)
		}
	}
	return items, nil
}
