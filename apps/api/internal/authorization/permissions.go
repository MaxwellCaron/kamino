package authorization

import "slices"

type InventoryPermission string

const (
	InventoryPermissionView              InventoryPermission = "view"
	InventoryPermissionCreateVM          InventoryPermission = "createVm"
	InventoryPermissionCreateFolder      InventoryPermission = "createFolder"
	InventoryPermissionRenameVM          InventoryPermission = "renameVm"
	InventoryPermissionRenameFolder      InventoryPermission = "renameFolder"
	InventoryPermissionDeleteVM          InventoryPermission = "deleteVm"
	InventoryPermissionDeleteFolder      InventoryPermission = "deleteFolder"
	InventoryPermissionMoveVM            InventoryPermission = "moveVm"
	InventoryPermissionMoveFolder        InventoryPermission = "moveFolder"
	InventoryPermissionPowerVM           InventoryPermission = "powerVm"
	InventoryPermissionConsoleVM         InventoryPermission = "consoleVm"
	InventoryPermissionCloneVM           InventoryPermission = "cloneVm"
	InventoryPermissionViewSnapshots     InventoryPermission = "viewSnapshots"
	InventoryPermissionSnapshotVM        InventoryPermission = "snapshotVm"
	InventoryPermissionTemplateVM        InventoryPermission = "templateVm"
	InventoryPermissionManagePermissions InventoryPermission = "managePermissions"
	InventoryPermissionEditVMHardware    InventoryPermission = "editVmHardware"
)

type Mask int64

const (
	View Mask = 1 << iota
	CreateVM
	CreateFolder
	RenameVM
	RenameFolder
	DeleteVM
	DeleteFolder
	MoveVM
	MoveFolder
	PowerVM
	ConsoleVM
	CloneVM
	SnapshotVM
	TemplateVM
	ManagePermissions
	EditVMHardware
	ViewSnapshots
)

var inventoryActions = []struct {
	key InventoryPermission
	bit Mask
}{
	{InventoryPermissionView, View},
	{InventoryPermissionManagePermissions, ManagePermissions},
	{InventoryPermissionCreateFolder, CreateFolder},
	{InventoryPermissionRenameFolder, RenameFolder},
	{InventoryPermissionDeleteFolder, DeleteFolder},
	{InventoryPermissionMoveFolder, MoveFolder},
	{InventoryPermissionCreateVM, CreateVM},
	{InventoryPermissionEditVMHardware, EditVMHardware},
	{InventoryPermissionRenameVM, RenameVM},
	{InventoryPermissionDeleteVM, DeleteVM},
	{InventoryPermissionMoveVM, MoveVM},
	{InventoryPermissionPowerVM, PowerVM},
	{InventoryPermissionConsoleVM, ConsoleVM},
	{InventoryPermissionCloneVM, CloneVM},
	{InventoryPermissionViewSnapshots, ViewSnapshots},
	{InventoryPermissionSnapshotVM, SnapshotVM},
	{InventoryPermissionTemplateVM, TemplateVM},
	{"rollbackSnapshotVm", RollbackSnapshotVM},
	{"migrateVm", MigrateVM},
}

type EffectivePermissions struct {
	AllowedMask Mask `json:"allowed_mask"`
}

func (m Mask) Has(required Mask) bool {
	return (m & required) == required
}

func (p EffectivePermissions) Actions() []InventoryPermission {
	actions := []InventoryPermission{}
	for _, def := range inventoryActions {
		if p.Has(def.bit) {
			actions = append(actions, def.key)
		}
	}
	return actions
}

func (p EffectivePermissions) Has(required Mask) bool {
	return p.AllowedMask.Has(required)
}

type EffectiveManagementPermissions struct {
	Grants []ManagementPermission `json:"grants"`
}

func (p EffectiveManagementPermissions) Has(required ManagementPermission) bool {
	for _, grant := range p.Grants {
		if grant == required {
			return true
		}
	}

	return false
}

type ManagementPermission string

const (
	ManagementPermissionAdministrator ManagementPermission = "administrator"
	ManagementPermissionManager       ManagementPermission = "manager"
)

type ManagementPermissionDefinition struct {
	Key           ManagementPermission   `json:"key"`
	Label         string                 `json:"label"`
	Description   string                 `json:"description"`
	SectionKey    string                 `json:"section_key"`
	SectionLabel  string                 `json:"section_label"`
	SectionOrder  int                    `json:"section_order"`
	Order         int                    `json:"order"`
	Dangerous     bool                   `json:"dangerous"`
	BootstrapOnly bool                   `json:"bootstrap_only"`
	Implies       []ManagementPermission `json:"-"`
}

var managementPermissionDefinitions = []ManagementPermissionDefinition{
	{
		Key:           ManagementPermissionAdministrator,
		Label:         "Administrator",
		Description:   "Full management access, including administration surfaces and management role assignment.",
		SectionKey:    "roles",
		SectionLabel:  "Roles",
		SectionOrder:  0,
		Order:         0,
		Dangerous:     true,
		BootstrapOnly: true,
		Implies:       []ManagementPermission{ManagementPermissionManager},
	},
	{
		Key:          ManagementPermissionManager,
		Label:        "Manager",
		Description:  "Can develop and publish pods and manage their clones.",
		SectionKey:   "roles",
		SectionLabel: "Roles",
		SectionOrder: 0,
		Order:        1,
	},
}

var managementPermissionDefinitionsByKey = func() map[ManagementPermission]ManagementPermissionDefinition {
	byKey := make(map[ManagementPermission]ManagementPermissionDefinition, len(managementPermissionDefinitions))
	for _, definition := range managementPermissionDefinitions {
		byKey[definition.Key] = definition
	}

	return byKey
}()

func ManagementPermissionCatalog() []ManagementPermissionDefinition {
	return slices.Clone(managementPermissionDefinitions)
}

func NormalizeDirectManagementPermissions(
	permissions []ManagementPermission,
) ([]ManagementPermission, error) {
	set := make(map[ManagementPermission]struct{}, len(permissions))
	for _, permission := range permissions {
		definition, ok := managementPermissionDefinitionsByKey[permission]
		if !ok {
			return nil, ErrUnknownManagementPermission
		}
		set[definition.Key] = struct{}{}
	}

	return sortManagementPermissions(set), nil
}

func ExpandEffectiveManagementPermissions(
	permissions []ManagementPermission,
) ([]ManagementPermission, error) {
	direct, err := NormalizeDirectManagementPermissions(permissions)
	if err != nil {
		return nil, err
	}

	set := make(map[ManagementPermission]struct{}, len(direct))
	for _, permission := range direct {
		set[permission] = struct{}{}
	}

	for changed := true; changed; {
		changed = false
		for permission := range set {
			definition := managementPermissionDefinitionsByKey[permission]
			for _, implied := range definition.Implies {
				if _, ok := set[implied]; ok {
					continue
				}
				set[implied] = struct{}{}
				changed = true
			}
		}
	}

	return sortManagementPermissions(set), nil
}

func sortManagementPermissions(
	set map[ManagementPermission]struct{},
) []ManagementPermission {
	permissions := make([]ManagementPermission, 0, len(set))
	for permission := range set {
		permissions = append(permissions, permission)
	}

	slices.SortFunc(permissions, func(a, b ManagementPermission) int {
		definitionA := managementPermissionDefinitionsByKey[a]
		definitionB := managementPermissionDefinitionsByKey[b]

		switch {
		case definitionA.SectionOrder != definitionB.SectionOrder:
			return definitionA.SectionOrder - definitionB.SectionOrder
		case definitionA.Order != definitionB.Order:
			return definitionA.Order - definitionB.Order
		case string(a) < string(b):
			return -1
		case string(a) > string(b):
			return 1
		default:
			return 0
		}
	})

	return permissions
}
