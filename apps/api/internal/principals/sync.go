package principals

import (
	"context"
	"fmt"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pin the database snapshot before reading the provider. A concurrent creation
// cannot look missing, and a concurrent edit to an existing row aborts the scan.
func BeginSync(ctx context.Context, db *pgxpool.Pool) (pgx.Tx, error) {
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	locked, err := database.New(tx).TryLockPrincipalSync(ctx)
	if err == nil && !locked {
		err = fmt.Errorf("principal sync already in progress")
	}
	if err != nil {
		tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}
