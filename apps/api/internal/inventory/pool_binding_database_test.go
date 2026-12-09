package inventory

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFolderPoolOwnershipDatabase(t *testing.T) {
	dsn := os.Getenv("KAMINO_SYNC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a disposable PostgreSQL database")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewService(db, nil, nil)
	q := database.New(db)
	root, err := q.CreateRootFolder(ctx, "Binding_"+uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	defer q.DeleteInventoryItem(ctx, root)
	child := func(parent uuid.UUID, name string) uuid.UUID {
		t.Helper()
		id, err := q.CreateChildFolder(ctx, database.CreateChildFolderParams{ParentID: &parent, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	lab := child(root, "lab")
	sub := child(lab, "sub")
	external, owned := "External-"+uuid.NewString(), "Owned-"+uuid.NewString()
	bind := func(id uuid.UUID, pool *string, created bool) {
		t.Helper()
		if err := service.SetFolderPoolBinding(ctx, id, pool, created); err != nil {
			t.Fatal(err)
		}
	}
	bind(lab, &external, false)
	binding, err := service.FolderPoolBinding(ctx, sub)
	if err != nil || binding.BoundPoolID != nil || binding.EffectivePoolID != external || binding.SuggestedPoolID != external+"/sub" {
		t.Fatalf("inherited binding = %+v, %v", binding, err)
	}
	if err := service.SetFolderPoolBinding(ctx, sub, &external, false); !errors.Is(err, ErrPoolAlreadyBound) {
		t.Fatalf("conflicting binding: %v", err)
	}
	bind(sub, &owned, true)
	bind(sub, &owned, false)
	if err := q.UpdateInventoryItemName(ctx, database.UpdateInventoryItemNameParams{ID: lab, Name: "renamed"}); err != nil {
		t.Fatal(err)
	}
	plan, err := service.BuildFolderDeletionPlan(ctx, lab)
	if err != nil || !slices.Equal(plan.ProxmoxPools, []string{owned}) {
		t.Fatalf("planned pools = %v, %v", plan.ProxmoxPools, err)
	}
	bind(sub, nil, false)
	placement, err := service.ResolveFolderPlacement(ctx, sub)
	if err != nil || placement.FolderID != sub || placement.PoolID != external {
		t.Fatalf("unbound placement = %+v, %v", placement, err)
	}
}
