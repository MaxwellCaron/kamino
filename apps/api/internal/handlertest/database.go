package handlertest

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewTestDatabase applies the current schema to a private schema in the disposable test database.
func NewTestDatabase(t *testing.T, schemaPath string) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("KAMINO_SYNC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set KAMINO_SYNC_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	schema := "kamino_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg := db.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sql, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	// Only this test schema belongs to the fixture.
	schemaSQL := strings.Replace(string(sql), "ALTER DATABASE kamino SET timezone TO 'UTC';", "", 1)
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		t.Fatal(err)
	}
	return pool
}
