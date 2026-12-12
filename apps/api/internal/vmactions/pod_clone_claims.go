package vmactions

import (
	"context"
	"errors"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrPodAlreadyCloned = errors.New("pod already cloned")

type claimDB interface {
	database.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

type PodCloneClaims struct {
	db     claimDB
	owners func(context.Context, uuid.UUID, bool) ([]uuid.UUID, error)
}

func NewPodCloneClaims(db claimDB, owners func(context.Context, uuid.UUID, bool) ([]uuid.UUID, error)) *PodCloneClaims {
	return &PodCloneClaims{db: db, owners: owners}
}

func (c *PodCloneClaims) Claim(
	ctx context.Context,
	podID uuid.UUID,
	userPrincipalID uuid.UUID,
	action string,
	actorPrincipalID uuid.UUID,
) error {
	creating := action == "clone"
	ids, err := c.owners(ctx, userPrincipalID, creating)
	if err != nil {
		return err
	}
	tx, err := c.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	// In READ COMMITTED, the query following the lock sees the previous claimant's commit.
	if err := q.LockPodCloneClaims(ctx, podID); err != nil {
		return err
	}
	if creating {
		exists, err := q.PublishedCloneExistsForOwners(ctx, database.PublishedCloneExistsForOwnersParams{PodID: podID, OwnerIds: ids})
		if err != nil {
			return err
		}
		if exists {
			return ErrPodAlreadyCloned
		}
	}
	_, err = q.ClaimPodClone(ctx, database.ClaimPodCloneParams{
		RelatedOwnerIds:  ids,
		PodID:            podID,
		UserPrincipalID:  userPrincipalID,
		Action:           action,
		ActorPrincipalID: actorPrincipalID,
	})
	switch {
	case err == nil:
		return tx.Commit(ctx)
	case errors.Is(err, pgx.ErrNoRows):
		return ErrActionInProgress
	default:
		return err
	}
}

func (c *PodCloneClaims) Release(ctx context.Context, podID uuid.UUID, userPrincipalID uuid.UUID) error {
	return database.New(c.db).ReleasePodClone(ctx, database.ReleasePodCloneParams{
		PodID:           podID,
		UserPrincipalID: userPrincipalID,
	})
}

func (c *PodCloneClaims) ClearAll(ctx context.Context) (int64, error) {
	return database.New(c.db).DeleteAllPodCloneClaims(ctx)
}
