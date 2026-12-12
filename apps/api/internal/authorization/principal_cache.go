package authorization

import (
	"context"
	"sync"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/google/uuid"
)

type principalCacheKey struct{}

// principalCache shares a live subject lookup across authorization checks in one request.
type principalCache struct {
	mu   sync.Mutex
	data map[uuid.UUID]principals.Membership
}

// WithPrincipalCache returns a context carrying a per-request cache
func WithPrincipalCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, principalCacheKey{}, &principalCache{
		data: make(map[uuid.UUID]principals.Membership),
	})
}

func (s *Service) Membership(ctx context.Context, principalID uuid.UUID) (principals.Membership, error) {
	cache, _ := ctx.Value(principalCacheKey{}).(*principalCache)
	if cache != nil {
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if membership, ok := cache.data[principalID]; ok {
			return membership, nil
		}
	}
	var membership principals.Membership
	var err error
	if s.RealmMembership != nil {
		membership, err = s.RealmMembership(ctx, principalID)
	} else {
		membership.PrincipalIDs, err = database.New(s.db).ListEffectivePrincipalIDs(ctx, principalID)
	}
	if err == nil && cache != nil {
		cache.data[principalID] = membership
	}
	return membership, err
}

func HasProtectedPrincipalAccess(
	ctx context.Context,
	db dbtx,
	principalID uuid.UUID,
	protectedPrincipalIDs map[uuid.UUID]struct{},
) (bool, error) {
	if len(protectedPrincipalIDs) == 0 {
		return false, nil
	}

	effectivePrincipalIDs, err := database.New(db).ListEffectivePrincipalIDs(ctx, principalID)
	if err != nil {
		return false, err
	}

	return containsProtectedPrincipal(effectivePrincipalIDs, protectedPrincipalIDs), nil
}

func containsProtectedPrincipal(ids []uuid.UUID, protectedPrincipalIDs map[uuid.UUID]struct{}) bool {
	for _, effectivePrincipalID := range ids {
		if _, ok := protectedPrincipalIDs[effectivePrincipalID]; ok {
			return true
		}
	}

	return false
}
