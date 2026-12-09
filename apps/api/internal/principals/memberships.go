package principals

import (
	"context"
	"fmt"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Mark the principal even when the target membership is already absent. A
// full scan that read an earlier provider snapshot must then restart.
func markMembershipChange(ctx context.Context, q *database.Queries, id uuid.UUID) error {
	changed, err := q.MarkPrincipalMembershipChange(ctx, id)
	if err == nil && changed == 0 {
		return ErrPrincipalNotFound
	}
	return err
}

func StoreMembership(ctx context.Context, pool *pgxpool.Pool, groupID, memberID uuid.UUID, add bool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := database.New(tx)
		if err := markMembershipChange(ctx, q, memberID); err != nil {
			return err
		}
		if add {
			return q.InsertGroupMembership(ctx, database.InsertGroupMembershipParams{GroupID: groupID, MemberID: memberID})
		}
		return q.DeleteGroupMembership(ctx, database.DeleteGroupMembershipParams{GroupID: groupID, MemberID: memberID})
	})
}

// ReplaceStoredUserGroups reconciles Kamino's membership rows after the
// provider has accepted an exact user-group assignment.
func ReplaceStoredUserGroups(
	ctx context.Context,
	q *database.Queries,
	userID uuid.UUID,
	groupIDs []uuid.UUID,
) error {
	if err := markMembershipChange(ctx, q, userID); err != nil {
		return err
	}
	currentGroups, err := q.GetUserGroups(ctx, userID)
	if err != nil {
		return fmt.Errorf("load stored user groups: %w", err)
	}

	desired := make(map[uuid.UUID]struct{}, len(groupIDs))
	for _, groupID := range groupIDs {
		desired[groupID] = struct{}{}
	}

	for _, group := range currentGroups {
		if _, keep := desired[group.ID]; keep {
			continue
		}
		if err := q.DeleteGroupMembership(ctx, database.DeleteGroupMembershipParams{
			GroupID:  group.ID,
			MemberID: userID,
		}); err != nil {
			return fmt.Errorf("delete stored group membership: %w", err)
		}
	}

	for groupID := range desired {
		if err := q.InsertGroupMembership(ctx, database.InsertGroupMembershipParams{
			GroupID:  groupID,
			MemberID: userID,
		}); err != nil {
			return fmt.Errorf("insert stored group membership: %w", err)
		}
	}

	return nil
}
