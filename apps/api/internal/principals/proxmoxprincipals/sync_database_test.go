package proxmoxprincipals

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/auth"
	"github.com/MaxwellCaron/kamino/internal/principals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Exercise the schema triggers, foreign keys and provider transaction together.
func TestPrincipalLifecycleDatabase(t *testing.T) {
	url := os.Getenv("KAMINO_SYNC_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set KAMINO_SYNC_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := "principal_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	cfg := db.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sql, err := os.ReadFile("../../../database/schema/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	// The regression fixture owns a schema, so leave database configuration to its owner.
	schemaSQL := strings.Replace(string(sql), "ALTER DATABASE kamino SET timezone TO 'UTC';", "", 1)
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		t.Fatal(err)
	}

	client := &fakeAccessClient{users: []proxmox.AccessUser{{UserID: "admin@pve", Enable: 1}, {UserID: "alice@pve", Enable: 1, Groups: "Team"}}, groups: []proxmox.AccessGroup{{GroupID: "Team"}}}
	syncer := NewSync(pool, client)
	syncNow := func() {
		t.Helper()
		if err := syncer.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	syncNow()
	q := database.New(pool)
	id, err := q.GetPrincipalProviderByType(ctx, database.PrincipalProviderTypeProxmox)
	if err != nil {
		t.Fatal(err)
	}
	lookup := database.GetPrincipalByExternalIDParams{ProviderID: id, ExternalID: "alice@pve"}
	old, err := q.GetPrincipalByExternalID(ctx, lookup)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{db: pool, client: client}
	if err := svc.UpdateUser(ctx, old.ID, "alice@pve", "Alice Test", "initial"); err != nil {
		t.Fatal(err)
	}
	syncNow()
	edited, err := q.GetPrincipalByID(ctx, old.ID)
	if err != nil || edited.FullName == nil || *edited.FullName != "Alice Test" || edited.Description == nil || *edited.Description != "initial" {
		t.Fatalf("profile after full sync = %+v, %v", edited, err)
	}
	if err := svc.UpdateUser(ctx, old.ID, "alice@pve", "", ""); err != nil {
		t.Fatal(err)
	}
	syncNow()
	edited, err = q.GetPrincipalByID(ctx, old.ID)
	if err != nil || edited.FullName != nil || edited.Description != nil {
		t.Fatalf("cleared profile = %+v, %v", edited, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO requests(family, kind, requester_principal_id) VALUES ('inventory','inventory.vm.power',$1)", old.ID); err != nil {
		t.Fatal(err)
	}
	sm := auth.NewSessionManager(pool)
	token, session, err := sm.CreateSession(ctx, old.ID, "agent", "")
	if err != nil {
		t.Fatal(err)
	}

	client.users[1].Enable = 0
	syncNow()
	if err := sm.ValidateAccessSession(ctx, session.ID, old.ID); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("disabled access session = %v", err)
	}
	if _, _, err := sm.RefreshSession(ctx, token, "agent", ""); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("disabled refresh = %v", err)
	}
	if _, _, err := sm.CreateSession(ctx, old.ID, "agent", ""); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("disabled session creation = %v", err)
	}

	client.users[1].Enable = 1
	syncNow()
	if err := sm.ValidateLiveSession(ctx, session.ID, old.ID); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("old live session after re-enable = %v", err)
	}

	client.users = client.users[:1]
	client.groups[0].Users = "unknown@pve"
	if err := syncer.Run(ctx); err == nil {
		t.Fatal("accepted partial snapshot")
	}
	if _, err := q.GetPrincipalByExternalID(ctx, lookup); err != nil {
		t.Fatalf("partial snapshot retired principal: %v", err)
	}

	client.groups[0].Users = ""
	syncNow()
	if _, err := q.GetPrincipalByExternalID(ctx, lookup); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("retired principal lookup = %v", err)
	}
	var retained bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM requests JOIN principals p ON p.id=requester_principal_id WHERE p.id=$1 AND retired_at IS NOT NULL)", old.ID).Scan(&retained); err != nil || !retained {
		t.Fatalf("retained history = %v, %v", retained, err)
	}

	client.users = append(client.users, proxmox.AccessUser{UserID: "alice@pve", Enable: 1})
	syncNow()
	replacement, err := q.GetPrincipalByExternalID(ctx, lookup)
	if err != nil || replacement.ID == old.ID {
		t.Fatalf("reused identity = %v, %v", replacement.ID, err)
	}
	groups, err := q.GetUserGroups(ctx, replacement.ID)
	if err != nil || len(groups) != 0 {
		t.Fatalf("replacement memberships = %v, %v", groups, err)
	}
	// Even a no-op local removal invalidates an older scan which observed the edge.
	stale, err := principals.BeginSync(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	defer stale.Rollback(ctx)
	group, err := q.GetPrincipalByExternalID(ctx, database.GetPrincipalByExternalIDParams{ProviderID: id, ExternalID: "Team"})
	if err != nil {
		t.Fatal(err)
	}
	if err := principals.StoreMembership(ctx, pool, group.ID, replacement.ID, false); err != nil {
		t.Fatal(err)
	}
	_, err = database.New(stale).UpsertSyncedPrincipal(ctx, database.UpsertSyncedPrincipalParams{ProviderID: id, PrincipalType: database.PrincipalTypeUser, ExternalID: "alice@pve", Name: replacement.Name, Enabled: true, CreatedAt: principalCreatedAtParam(time.Now())})
	var conflict *pgconn.PgError
	if !errors.As(err, &conflict) || conflict.Code != "40001" {
		t.Fatalf("stale scan after membership change = %v", err)
	}

}
