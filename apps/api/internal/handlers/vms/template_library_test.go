package vms

import (
	"context"
	"testing"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/inventoryops"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type fakeTemplateLibraryReader struct {
	fallbackFolderID uuid.UUID
	items            map[uuid.UUID]database.GetInventoryItemByIDRow
	rows             []database.GetAllInventoryItemsRow
}

func TestLoadTemplateLibraryOptionsUsesOnlyDirectTemplateChildren(t *testing.T) {
	t.Parallel()

	folderID := uuid.New()
	otherFolderID := uuid.New()
	directTemplateID := uuid.New()
	node := "pve1"
	vmid := int32(101)
	isTemplate := true
	isVM := false

	reader := &fakeTemplateLibraryReader{
		items: map[uuid.UUID]database.GetInventoryItemByIDRow{
			folderID: {ID: folderID, Kind: database.InventoryItemKindFolder},
		},
		rows: []database.GetAllInventoryItemsRow{
			{
				ID:         directTemplateID,
				ParentID:   &folderID,
				Kind:       database.InventoryItemKindVm,
				Name:       "Ubuntu",
				Node:       &node,
				Vmid:       &vmid,
				IsTemplate: &isTemplate,
			},
			{
				ID:         uuid.New(),
				ParentID:   &otherFolderID,
				Kind:       database.InventoryItemKindVm,
				Name:       "Outside",
				Node:       &node,
				Vmid:       &vmid,
				IsTemplate: &isTemplate,
			},
			{
				ID:         uuid.New(),
				ParentID:   &folderID,
				Kind:       database.InventoryItemKindVm,
				Name:       "Not a template",
				Node:       &node,
				Vmid:       &vmid,
				IsTemplate: &isVM,
			},
		},
	}

	options, err := inventoryops.LoadTemplateLibraryOptions(context.Background(), reader, folderID)
	if err != nil {
		t.Fatalf("loadTemplateLibraryOptions() error = %v", err)
	}
	if len(options) != 1 || options[0].ID != directTemplateID {
		t.Fatalf("options = %#v, want only configured folder template %s", options, directTemplateID)
	}
}

func TestTemplateCloneRequiresNativeClonePrivilege(t *testing.T) {
	_, e := resolveVMCloneSource(context.Background(), &fakeVMAuthz{requireErr: authorization.ErrForbidden}, &fakeVMProxmox{}, uuid.New(), uuid.New())
	if e == nil || e.Status != 403 {
		t.Fatalf("expected clone permission denial: %+v", e)
	}
}

func (f *fakeTemplateLibraryReader) FindFolderPath(
	context.Context,
	[]string,
) (uuid.UUID, bool, error) {
	return f.fallbackFolderID, f.fallbackFolderID != uuid.Nil, nil
}

func (f *fakeTemplateLibraryReader) GetInventoryItemByID(
	_ context.Context,
	id uuid.UUID,
) (database.GetInventoryItemByIDRow, error) {
	item, found := f.items[id]
	if !found {
		return database.GetInventoryItemByIDRow{}, pgx.ErrNoRows
	}
	return item, nil
}

func (f *fakeTemplateLibraryReader) GetAllInventoryItems(
	context.Context,
) ([]database.GetAllInventoryItemsRow, error) {
	return f.rows, nil
}
