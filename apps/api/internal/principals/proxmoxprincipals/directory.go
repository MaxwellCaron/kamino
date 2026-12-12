package proxmoxprincipals

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func getOrCreateProviderID(ctx context.Context, q *database.Queries) (uuid.UUID, error) {
	id, err := q.GetPrincipalProviderByType(ctx, database.PrincipalProviderTypeProxmox)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	return q.CreatePrincipalProvider(ctx, database.CreatePrincipalProviderParams{ProviderType: database.PrincipalProviderTypeProxmox, Name: "Proxmox"})
}

// Kamino stores stable references for pod ownership, audience and audit records.
// Profile fields and visibility on a directory response come from Proxmox.
func principalReferences(ctx context.Context, q *database.Queries, provider uuid.UUID, kind database.PrincipalType, names []string) (map[string]uuid.UUID, error) {
	result := make(map[string]uuid.UUID, len(names))
	if len(names) == 0 {
		return result, nil
	}
	if err := q.CreatePrincipalReferences(ctx, database.CreatePrincipalReferencesParams{ProviderID: provider, PrincipalType: kind, Names: names}); err != nil {
		return nil, err
	}
	refs, err := q.GetPrincipalReferences(ctx, database.GetPrincipalReferencesParams{ProviderID: provider, PrincipalType: kind, Names: names})
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		result[ref.ExternalID] = ref.ID
	}
	for _, name := range names {
		if result[name] == uuid.Nil {
			return nil, principals.ErrPrincipalNotFound
		}
	}
	return result, nil
}

func (s *Service) BootstrapGroupReference(ctx context.Context, name string) ([]uuid.UUID, error) {
	q := database.New(s.db)
	provider, err := getOrCreateProviderID(ctx, q)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, nil
	}
	if err := ValidateProxmoxGroupID(name); err != nil {
		return nil, err
	}
	refs, err := principalReferences(ctx, q, provider, database.PrincipalTypeGroup, []string{name})
	if err != nil {
		return nil, err
	}
	return []uuid.UUID{refs[name]}, nil
}

func userEnabled(u proxmox.AccessUser) bool {
	return u.Enable != 0 && (u.Expire == 0 || int64(u.Expire) > time.Now().Unix())
}

func (s *Service) ResolveSessionPrincipal(ctx context.Context, userid string) (uuid.UUID, error) {
	user, err := s.lookupAccessUser(ctx, userid)
	if err != nil {
		return uuid.Nil, err
	}
	if !userEnabled(user) {
		return uuid.Nil, principals.ErrInvalidCredentials
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	provider, err := getOrCreateProviderID(ctx, q)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := q.UpsertSyncedPrincipal(ctx, database.UpsertSyncedPrincipalParams{ProviderID: provider, PrincipalType: database.PrincipalTypeUser, ExternalID: userid, Name: &userid, FullName: accessUserFullName(user.FirstName, user.LastName), Description: user.Comment, Enabled: true, CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}})
	if err != nil {
		return uuid.Nil, err
	}
	groups, err := principalReferences(ctx, q, provider, database.PrincipalTypeGroup, proxmox.ParseAccessGroups(user.Groups))
	if err != nil {
		return uuid.Nil, err
	}
	ids := make([]uuid.UUID, 0, len(groups))
	for _, group := range groups {
		ids = append(ids, group)
	}
	if err := principals.ReplaceStoredUserGroups(ctx, q, id, ids); err != nil {
		return uuid.Nil, err
	}
	return id, tx.Commit(ctx)
}

func (s *Service) ListUsers(ctx context.Context) ([]principals.Entry, error) {
	users, err := s.client.ListAccessUsers(ctx)
	if err != nil {
		return nil, err
	}
	return s.userRows(ctx, users)
}

func (s *Service) userRows(ctx context.Context, users []proxmox.AccessUser) ([]principals.Entry, error) {
	names := make([]string, 0, len(users))
	for _, u := range users {
		names = append(names, u.UserID)
	}
	p, err := s.getProviderID(ctx)
	if err != nil {
		return nil, err
	}
	refs, err := principalReferences(ctx, database.New(s.db), p, database.PrincipalTypeUser, names)
	if err != nil {
		return nil, err
	}
	rows := make([]principals.Entry, 0, len(users))
	for _, u := range users {
		name := accessUserFullName(u.FirstName, u.LastName)
		enabled := userEnabled(u)
		rows = append(rows, principals.Entry{ID: refs[u.UserID], PrincipalType: database.PrincipalTypeUser, ExternalID: u.UserID, Name: u.UserID, FullName: &name, Description: &u.Comment, Status: &enabled})
	}
	return rows, nil
}

func (s *Service) ListGroups(ctx context.Context) ([]principals.Entry, error) {
	groups, err := s.client.ListAccessGroups(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(groups))
	for _, g := range groups {
		names = append(names, g.GroupID)
	}
	p, err := s.getProviderID(ctx)
	if err != nil {
		return nil, err
	}
	refs, err := principalReferences(ctx, database.New(s.db), p, database.PrincipalTypeGroup, names)
	if err != nil {
		return nil, err
	}
	rows := make([]principals.Entry, 0, len(groups))
	for _, g := range groups {
		count := len(proxmox.ParseAccessUsers(g.Users))
		rows = append(rows, principals.Entry{MemberCount: &count, ID: refs[g.GroupID], PrincipalType: database.PrincipalTypeGroup, ExternalID: g.GroupID, Name: g.GroupID, Description: &g.Comment})
	}
	return rows, nil
}

func (s *Service) GetGroupMembers(ctx context.Context, id uuid.UUID) ([]principals.Entry, error) {
	q := database.New(s.db)
	group, err := q.GetPrincipalByID(ctx, id)
	if err != nil {
		return nil, err
	}
	users, err := s.client.ListAccessUsers(ctx)
	if err != nil {
		return nil, err
	}
	users = slices.DeleteFunc(users, func(u proxmox.AccessUser) bool {
		return !slices.Contains(proxmox.ParseAccessGroups(u.Groups), group.ExternalID)
	})
	return s.userRows(ctx, users)
}

// CloneOwnerIDs gives the owners whose existing clones conflict with this target.
func (s *Service) CloneOwnerIDs(ctx context.Context, owner uuid.UUID, creating bool) ([]uuid.UUID, error) {
	q := database.New(s.db)
	ref, err := q.GetPrincipalByID(ctx, owner)
	if err != nil {
		return nil, err
	}
	if ref.PrincipalType == database.PrincipalTypeUser {
		membership, err := s.realmUserMembership(ctx, ref)
		return membership.PrincipalIDs, err
	}
	if !creating {
		// Existing group operations share the group's claim. A pending member claim
		// records its live groups and is detected even for callers without directory access.
		return []uuid.UUID{owner}, nil
	}
	groups, err := s.client.ListAccessGroups(ctx)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		if group.GroupID != ref.ExternalID {
			continue
		}
		members, err := q.GetPrincipalReferences(ctx, database.GetPrincipalReferencesParams{ProviderID: ref.ProviderID, PrincipalType: database.PrincipalTypeUser, Names: proxmox.ParseAccessUsers(group.Users)})
		if err != nil {
			return nil, err
		}
		ids := []uuid.UUID{owner}
		for _, member := range members {
			ids = append(ids, member.ID)
		}
		return ids, nil
	}
	return nil, principals.ErrPrincipalNotFound
}

// Membership maps current realm groups to existing Kamino grant and pod references.
func (s *Service) Membership(ctx context.Context, id uuid.UUID) (principals.Membership, error) {
	q := database.New(s.db)
	ref, err := q.GetPrincipalByID(ctx, id)
	if err != nil {
		return principals.Membership{}, err
	}
	return s.realmUserMembership(ctx, ref)
}

func (s *Service) realmUserMembership(ctx context.Context, ref database.GetPrincipalByIDRow) (principals.Membership, error) {
	user, err := s.lookupAccessUser(ctx, ref.ExternalID)
	if err != nil {
		return principals.Membership{}, err
	}
	if !userEnabled(user) || ref.PrincipalType != database.PrincipalTypeUser {
		return principals.Membership{}, principals.ErrInvalidCredentials
	}
	names := proxmox.ParseAccessGroups(user.Groups)
	groups, err := database.New(s.db).GetRealmSubjectIDs(ctx, database.GetRealmSubjectIDsParams{ProviderID: ref.ProviderID, GroupNames: names})
	if err != nil {
		return principals.Membership{}, err
	}
	return principals.Membership{PrincipalIDs: append(groups, ref.ID), GroupCount: len(names)}, nil
}

func (s *Service) GetUserGroups(ctx context.Context, id uuid.UUID) ([]principals.Entry, error) {
	q := database.New(s.db)
	ref, err := q.GetPrincipalByID(ctx, id)
	if err != nil {
		return nil, err
	}
	u, err := s.lookupAccessUser(ctx, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	names := proxmox.ParseAccessGroups(u.Groups)
	refs, err := principalReferences(ctx, q, ref.ProviderID, database.PrincipalTypeGroup, names)
	if err != nil {
		return nil, err
	}
	groups := make([]principals.Entry, 0, len(names))
	for _, name := range names {
		groups = append(groups, principals.Entry{ID: refs[name], ExternalID: name, Name: name, PrincipalType: database.PrincipalTypeGroup})
	}
	return groups, nil
}
