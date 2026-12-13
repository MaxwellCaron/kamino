package authorization

import (
	"context"
	"sync"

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
	membership, err := s.realmMembership(ctx, principalID)
	if err == nil && cache != nil {
		cache.data[principalID] = membership
	}
	return membership, err
}

func containsProtectedPrincipal(ids []uuid.UUID, protectedPrincipalIDs map[uuid.UUID]struct{}) bool {
	for _, effectivePrincipalID := range ids {
		if _, ok := protectedPrincipalIDs[effectivePrincipalID]; ok {
			return true
		}
	}

	return false
}
