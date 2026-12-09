package activedirectory

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type syncDirectoryReader interface {
	FetchGroups(ctx context.Context) ([]Group, error)
	FetchUsers(ctx context.Context) ([]User, error)
}

type Sync struct {
	db     *pgxpool.Pool
	client syncDirectoryReader
}

// NewSync creates a new AD sync service.
// The reader-only client boundary prevents sync from mutating AD.
func NewSync(db *pgxpool.Pool, client syncDirectoryReader) *Sync {
	return &Sync{db: db, client: client}
}

func principalCreatedAtParam(createdAt time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: createdAt.UTC(), Valid: true}
}

// Run performs a full sync: fetches users/groups from AD, upserts them as
// principals, syncs group memberships, and removes stale entries.
func (s *Sync) Run(ctx context.Context) error {
	log.Println("Starting Active Directory sync")

	tx, err := principals.BeginSync(ctx, s.db)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	groups, err := s.client.FetchGroups(ctx)
	if err != nil {
		return fmt.Errorf("fetching AD groups: %w", err)
	}

	users, err := s.client.FetchUsers(ctx)
	if err != nil {
		return fmt.Errorf("fetching AD users: %w", err)
	}

	q := database.New(tx)

	providerID, err := ensureProvider(ctx, q)
	if err != nil {
		return fmt.Errorf("ensuring provider: %w", err)
	}

	dnToID := make(map[string]uuid.UUID, len(groups)+len(users))
	groupIDs := make(map[uuid.UUID]bool, len(groups))
	keptSIDs := make([]string, 0, len(groups)+len(users))

	for _, g := range groups {
		id, err := q.UpsertSyncedPrincipal(ctx, database.UpsertSyncedPrincipalParams{
			ProviderID:    providerID,
			PrincipalType: database.PrincipalTypeGroup,
			ExternalID:    g.SID,
			Name:          &g.Name,
			Description:   g.Description,
			Enabled:       true,
			CreatedAt:     principalCreatedAtParam(g.CreatedAt),
		})
		if err != nil {
			return fmt.Errorf("upserting group %q: %w", g.Name, err)
		}
		dnToID[strings.ToLower(g.DN)] = id
		groupIDs[id] = true
		keptSIDs = append(keptSIDs, g.SID)
	}

	for _, u := range users {
		id, err := q.UpsertSyncedPrincipal(ctx, database.UpsertSyncedPrincipalParams{
			ProviderID:    providerID,
			PrincipalType: database.PrincipalTypeUser,
			ExternalID:    u.SID,
			Name:          &u.Username,
			FullName:      strings.TrimSpace(u.FullName),
			Description:   u.Description,
			Enabled:       u.Enabled,
			CreatedAt:     principalCreatedAtParam(u.CreatedAt),
		})
		if err != nil {
			return fmt.Errorf("upserting user %q: %w", u.Username, err)
		}

		dnToID[strings.ToLower(u.DN)] = id
		keptSIDs = append(keptSIDs, u.SID)
	}

	removed, err := q.RetireMissingPrincipals(ctx, database.RetireMissingPrincipalsParams{
		ProviderID:      providerID,
		KeptExternalIds: keptSIDs,
	})
	if err != nil {
		return fmt.Errorf("retiring missing principals: %w", err)
	}

	if err := q.DeleteGroupMembershipsByProvider(ctx, providerID); err != nil {
		return fmt.Errorf("clearing group memberships: %w", err)
	}

	groupEdges := make(map[uuid.UUID][]uuid.UUID)
	for _, g := range groups {
		groupID, ok := dnToID[strings.ToLower(g.DN)]
		if !ok {
			continue
		}
		for _, memberDN := range g.MemberDNs {
			memberID, ok := dnToID[strings.ToLower(memberDN)]
			if !ok {
				// Member is outside the search base OU — skip
				continue
			}
			if memberID == groupID {
				log.Printf("Warning: skipping self-membership for AD group %q", g.Name)
				continue
			}
			if groupIDs[memberID] && createsCycle(groupEdges, groupID, memberID) {
				log.Printf("Warning: skipping AD membership %q -> %q: would create a nested-group cycle", g.Name, memberDN)
				continue
			}
			if err := q.InsertGroupMembership(ctx, database.InsertGroupMembershipParams{
				GroupID:  groupID,
				MemberID: memberID,
			}); err != nil {
				return fmt.Errorf("inserting membership: %w", err)
			}
			if groupIDs[memberID] {
				groupEdges[groupID] = append(groupEdges[groupID], memberID)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	if removed > 0 {
		log.Printf("Retired %d missing principals", removed)
	}

	log.Printf("AD sync complete: %d groups, %d users", len(groups), len(users))
	return nil
}

// createsCycle reports whether adding edge groupID -> memberID to the
// group-membership graph would let memberID reach groupID.
func createsCycle(children map[uuid.UUID][]uuid.UUID, groupID, memberID uuid.UUID) bool {
	stack := []uuid.UUID{memberID}
	seen := map[uuid.UUID]bool{}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == groupID {
			return true
		}
		if seen[current] {
			continue
		}
		seen[current] = true
		stack = append(stack, children[current]...)
	}
	return false
}

func ensureProvider(ctx context.Context, q *database.Queries) (uuid.UUID, error) {
	id, err := q.GetPrincipalProviderByType(ctx, database.PrincipalProviderTypeActiveDirectory)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	return q.CreatePrincipalProvider(ctx, database.CreatePrincipalProviderParams{
		ProviderType: database.PrincipalProviderTypeActiveDirectory,
		Name:         "Active Directory",
	})
}
