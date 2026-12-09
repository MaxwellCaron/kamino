package proxmoxprincipals

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type syncAccessReader interface {
	CheckPrincipalListAccess(ctx context.Context, group string) error
	ListAccessUsers(ctx context.Context) ([]proxmox.AccessUser, error)
	ListAccessGroups(ctx context.Context) ([]proxmox.AccessGroup, error)
}

type Sync struct {
	db     *pgxpool.Pool
	client syncAccessReader
}

// NewSync accepts only provider read operations so sync cannot mutate Proxmox.
func NewSync(db *pgxpool.Pool, client syncAccessReader) *Sync {
	return &Sync{db: db, client: client}
}

func principalCreatedAtParam(createdAt time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: createdAt.UTC(), Valid: true}
}

func (s *Sync) Run(ctx context.Context) error {
	log.Println("Starting Proxmox principal sync")

	tx, err := principals.BeginSync(ctx, s.db)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := s.client.CheckPrincipalListAccess(ctx, ""); err != nil {
		return err
	}
	groups, err := s.client.ListAccessGroups(ctx)
	if err != nil {
		return fmt.Errorf("fetching Proxmox groups: %w", err)
	}

	users, err := s.client.ListAccessUsers(ctx)
	if err != nil {
		return fmt.Errorf("fetching Proxmox users: %w", err)
	}

	q := database.New(tx)
	providerID, err := ensureProvider(ctx, q)
	if err != nil {
		return fmt.Errorf("ensuring provider: %w", err)
	}

	groupExternalToID := make(map[string]uuid.UUID, len(groups))
	userExternalToID := make(map[string]uuid.UUID, len(users))
	keptExternalIDs := make([]string, 0, len(groups)+len(users))
	now := time.Now().UTC()

	for _, group := range groups {
		groupID := strings.TrimSpace(group.GroupID)
		if groupID == "" {
			return fmt.Errorf("incomplete Proxmox group entry")
		}
		name := groupID
		id, err := q.UpsertSyncedPrincipal(ctx, database.UpsertSyncedPrincipalParams{
			ProviderID:    providerID,
			PrincipalType: database.PrincipalTypeGroup,
			ExternalID:    groupID,
			Name:          &name,
			Description:   strings.TrimSpace(group.Comment),
			Enabled:       true,
			CreatedAt:     principalCreatedAtParam(now),
		})
		if err != nil {
			return fmt.Errorf("upserting group %q: %w", groupID, err)
		}
		groupExternalToID[groupID] = id
		keptExternalIDs = append(keptExternalIDs, groupID)
	}

	for _, user := range users {
		userID := strings.TrimSpace(user.UserID)
		if userID == "" {
			return fmt.Errorf("incomplete Proxmox user entry")
		}
		name := userID
		id, err := q.UpsertSyncedPrincipal(ctx, database.UpsertSyncedPrincipalParams{
			ProviderID:    providerID,
			PrincipalType: database.PrincipalTypeUser,
			ExternalID:    userID,
			Name:          &name,
			Description:   strings.TrimSpace(user.Comment),
			FullName:      accessUserFullName(user.FirstName, user.LastName),
			Enabled:       user.Enable == 1 && (user.Expire == 0 || int64(user.Expire) > now.Unix()),
			CreatedAt:     principalCreatedAtParam(now),
		})
		if err != nil {
			return fmt.Errorf("upserting user %q: %w", userID, err)
		}

		userExternalToID[userID] = id
		keptExternalIDs = append(keptExternalIDs, userID)
	}

	if len(users) == 0 {
		return fmt.Errorf("incomplete Proxmox snapshot: the authenticated account is missing")
	}
	storedGroups, err := q.GetAllGroups(ctx, providerID)
	if err != nil {
		return err
	}
	for _, group := range storedGroups {
		if _, present := groupExternalToID[group.ExternalID]; !present {
			if err := s.client.CheckPrincipalListAccess(ctx, group.ExternalID); err != nil {
				return err
			}
		}
	}
	removed, err := q.RetireMissingPrincipals(ctx, database.RetireMissingPrincipalsParams{
		ProviderID:      providerID,
		KeptExternalIds: keptExternalIDs,
	})
	if err != nil {
		return fmt.Errorf("retiring missing principals: %w", err)
	}

	if err := q.DeleteGroupMembershipsByProvider(ctx, providerID); err != nil {
		return fmt.Errorf("clearing group memberships: %w", err)
	}

	for _, membership := range proxmoxMemberships(users, groups) {
		memberID, ok := userExternalToID[membership.userID]
		if !ok {
			return fmt.Errorf("incomplete access snapshot: unknown member %q", membership.userID)
		}
		groupPrincipalID, ok := groupExternalToID[membership.groupID]
		if !ok {
			return fmt.Errorf("incomplete access snapshot: unknown group %q", membership.groupID)
		}
		if err := q.InsertGroupMembership(ctx, database.InsertGroupMembershipParams{
			GroupID:  groupPrincipalID,
			MemberID: memberID,
		}); err != nil {
			return fmt.Errorf("inserting membership for user %q: %w", membership.userID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	if removed > 0 {
		log.Printf("Retired %d missing Proxmox principals", removed)
	}

	log.Printf("Proxmox principal sync complete: %d groups, %d users", len(groups), len(users))
	return nil
}

type proxmoxMembership struct {
	groupID string
	userID  string
}

func proxmoxMemberships(users []proxmox.AccessUser, groups []proxmox.AccessGroup) []proxmoxMembership {
	seen := make(map[proxmoxMembership]struct{})
	memberships := make([]proxmoxMembership, 0)

	add := func(groupID, userID string) {
		membership := proxmoxMembership{
			groupID: strings.TrimSpace(groupID),
			userID:  strings.TrimSpace(userID),
		}
		if membership.groupID == "" || membership.userID == "" {
			return
		}
		if _, ok := seen[membership]; ok {
			return
		}
		seen[membership] = struct{}{}
		memberships = append(memberships, membership)
	}

	for _, user := range users {
		userID := strings.TrimSpace(user.UserID)
		for _, groupID := range proxmox.ParseAccessGroups(user.Groups) {
			add(groupID, userID)
		}
	}
	for _, group := range groups {
		groupID := strings.TrimSpace(group.GroupID)
		for _, userID := range proxmox.ParseAccessUsers(group.Users) {
			add(groupID, userID)
		}
	}

	return memberships
}

func ensureProvider(ctx context.Context, q *database.Queries) (uuid.UUID, error) {
	id, err := q.GetPrincipalProviderByType(ctx, database.PrincipalProviderTypeProxmox)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	return q.CreatePrincipalProvider(ctx, database.CreatePrincipalProviderParams{
		ProviderType: database.PrincipalProviderTypeProxmox,
		Name:         "Proxmox",
	})
}
