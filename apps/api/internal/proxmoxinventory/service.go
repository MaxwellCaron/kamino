package proxmoxinventory

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

type provider interface {
	DeletePool(context.Context, string) error
	UpdatePoolComment(context.Context, string, string) error
	CreatePool(context.Context, string, *string) error
	CountPoolGuests(context.Context, string) (int32, error)
	PoolMembers(context.Context, string) ([]proxmox.PoolMember, error)
	UpdatePoolMembers(context.Context, string, string, []string, bool) error
	ACLRules(context.Context) ([]proxmox.AccessRule, error)
	SetAccessRole(context.Context, string, string, string, string, bool, bool) error
	GetPools(context.Context) ([]proxmox.Pool, error)
	GetVMs(context.Context) ([]proxmox.VM, error)
	EffectivePermissions(context.Context, string) (map[string]map[string]int, error)
	GetVMIdentity(context.Context, proxmox.GuestType, string, int) (*proxmox.VMIdentity, error)
}

type Item struct {
	Row
	Path             string
	PoolID           string
	Guest            *proxmox.VM
	UpstreamUUID     uuid.UUID
	PinnedGuestType  string
	PinnedPool       string
	GlobalVMAllocate bool
	RootPoolAllocate bool
	Privileges       map[string]int
}

type Snapshot struct {
	Items    []Item
	index    map[uuid.UUID]int
	claimed  map[uuid.UUID]string
	verified sync.Map
	checks   singleflight.Group
}

func (s *Snapshot) Item(id uuid.UUID) (Item, error) {
	if i, ok := s.index[id]; ok {
		return s.Items[i], nil
	}
	return Item{}, pgx.ErrNoRows
}

type cacheEntry struct {
	snapshot *Snapshot
	expires  time.Time
}

type Service struct {
	px         provider
	db         *pgxpool.Pool
	mu         sync.Mutex
	cache      map[string]cacheEntry
	generation uint64
	flight     singleflight.Group
	moving     sync.Mutex
}

func New(px provider, db *pgxpool.Pool) *Service {
	return &Service{px: px, db: db, cache: make(map[string]cacheEntry)}
}

func (s *Service) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.cache)
	s.generation++
}

func (s *Service) List(ctx context.Context) (*Snapshot, error) {
	key := proxmox.SessionCacheKey(ctx)
	if key == "" {
		return nil, errors.New("inventory requires an active Proxmox user session")
	}
	s.mu.Lock()
	entry := s.cache[key]
	generation := s.generation
	s.mu.Unlock()
	if time.Now().Before(entry.expires) {
		return entry.snapshot, nil
	}
	v, err, _ := s.flight.Do(fmt.Sprintf("%d/%s", generation, key), func() (any, error) {
		s.mu.Lock()
		current := s.cache[key]
		s.mu.Unlock()
		if time.Now().Before(current.expires) {
			return current.snapshot, nil
		}
		snapshot, err := s.load(ctx)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if generation == s.generation {
			now := time.Now()
			for k, v := range s.cache {
				if !now.Before(v.expires) {
					delete(s.cache, k)
				}
			}
			s.cache[key] = cacheEntry{snapshot: snapshot, expires: now.Add(3 * time.Second)}
		}
		return snapshot, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*Snapshot), nil
}

func (s *Service) Resolve(ctx context.Context, id uuid.UUID) (Item, error) {
	snap, err := s.List(ctx)
	if err != nil {
		return Item{}, err
	}
	return snap.Item(id)
}

// AuthorizedItem always reads the effective path directly. The bulk permission response
// omits paths without explicit ACLs and cannot distinguish every inherited denial.
func (s *Service) AuthorizedItem(ctx context.Context, id uuid.UUID) (Item, error) {
	item, err := s.Resolve(ctx, id)
	if err != nil {
		return Item{}, err
	}
	perms, err := s.px.EffectivePermissions(ctx, item.Path)
	if err != nil {
		return Item{}, err
	}
	item.Privileges = perms[item.Path]
	if item.Kind == database.InventoryItemKindFolder {
		// PVE also permits allocating a new guest via inherited VM.Allocate on /vms.
		parents, err := s.px.EffectivePermissions(ctx, "/vms")
		if err != nil {
			return Item{}, err
		}
		item.GlobalVMAllocate = parents["/vms"]["VM.Allocate"] != 0
		if item.Path == "/" {
			parents, err = s.px.EffectivePermissions(ctx, "/pool")
			if err != nil {
				return Item{}, err
			}
			item.RootPoolAllocate = parents["/pool"]["Pool.Allocate"] != 0
		}
	}
	return item, nil
}

func (s *Service) load(ctx context.Context) (*Snapshot, error) {
	var pools []proxmox.Pool
	var guests []proxmox.VM
	var privileges map[string]map[string]int
	var folders []database.ListPoolReferencesRow
	var refs []database.ListGuestReferencesRow
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		pools, err = s.px.GetPools(ctx)
		return err
	})
	g.Go(func() error {
		var err error
		privileges, err = s.px.EffectivePermissions(ctx, "")
		return err
	})
	g.Go(func() error {
		var err error
		guests, err = s.px.GetVMs(ctx)
		if err != nil || s.db == nil {
			return err
		}
		ids := make([]int32, 0, len(guests))
		for _, v := range guests {
			ids = append(ids, int32(v.VMID))
		}
		refs, err = database.New(s.db).ListGuestReferences(ctx, ids)
		return err
	})
	if s.db != nil {
		g.Go(func() error {
			var err error
			folders, err = database.New(s.db).ListPoolReferences(ctx)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return build(pools, guests, privileges, folders, refs), nil
}

func (s *Service) VisibleStatuses(ctx context.Context) (map[int]string, error) {
	if proxmox.SessionCacheKey(ctx) == "" {
		return nil, errors.New("missing Proxmox user session")
	}
	guests, err := s.px.GetVMs(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int]string, len(guests))
	for _, v := range guests {
		out[v.VMID] = v.Status
	}
	return out, nil
}
