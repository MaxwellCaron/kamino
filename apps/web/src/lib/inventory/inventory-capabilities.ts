import type { ApiTreeNode, ApiTreeNodePermissions } from "./inventory-types"
import type { InventoryPermissionKey } from "./inventory-permissions"

export type InventoryCapability = {
  enabled: boolean
  visible: boolean
}

const FOLDER_ACTION_PERMISSION_KEYS = [
  "createFolder",
  "createVm",
  "renameFolder",
  "deleteFolder",
  "managePermissions",
] satisfies Array<InventoryPermissionKey>


function directCapability(enabled: boolean): InventoryCapability {
  return {
    enabled,
    visible: enabled,
  }
}

export function hasDirectInventoryCapability(
  permissions: ApiTreeNodePermissions | undefined,
  permission: InventoryPermissionKey
) {
  return permissions?.includes(permission) ?? false
}

function getDirectInventoryCapability(
  permissions: ApiTreeNodePermissions | undefined,
  permission: InventoryPermissionKey
) {
  return directCapability(hasDirectInventoryCapability(permissions, permission))
}

function hasAnyDirectInventoryCapability(
  permissions: ApiTreeNodePermissions | undefined,
  permissionsToCheck: Array<InventoryPermissionKey>
) {
  return permissionsToCheck.some((permission) =>
    hasDirectInventoryCapability(permissions, permission)
  )
}

export function getFolderCapabilities(
  permissions: ApiTreeNodePermissions | undefined
) {
  const createFolder = getDirectInventoryCapability(permissions, "createFolder")
  const createVm = getDirectInventoryCapability(permissions, "createVm")
  const rename = getDirectInventoryCapability(permissions, "renameFolder")
  const deleteFolder = getDirectInventoryCapability(permissions, "deleteFolder")
  const managePermissions = getDirectInventoryCapability(
    permissions,
    "managePermissions"
  )

  const hasCreateActions = createFolder.visible || createVm.visible
  const hasEditActions = rename.visible || managePermissions.visible

  return {
    createFolder,
    createVm,
    delete: deleteFolder,
    hasActions: hasCreateActions || hasEditActions || deleteFolder.visible,
    hasCreateActions,
    hasEditActions,
    managePermissions,
    rename,
  }
}

export function getVmCapabilities(
  permissions: ApiTreeNodePermissions | undefined,
  options: { guestType?: "qemu" | "lxc"; isTemplate?: boolean } = {}
) {
  const isLxc = options.guestType === "lxc"
  const clone = isLxc
    ? directCapability(false)
    : getDirectInventoryCapability(permissions, "cloneVm")
  const console = options.isTemplate
    ? directCapability(false)
    : getDirectInventoryCapability(permissions, "consoleVm")
  const deleteVm = getDirectInventoryCapability(permissions, "deleteVm")
  const editHardware =
    options.isTemplate || isLxc
      ? directCapability(false)
      : getDirectInventoryCapability(permissions, "editVmHardware")
  const managePermissions = getDirectInventoryCapability(
    permissions,
    "managePermissions"
  )
  const migrate =
    options.isTemplate || isLxc
      ? directCapability(false)
      : getDirectInventoryCapability(permissions, "migrateVm")
  const notes = getDirectInventoryCapability(permissions, "renameVm")
  const power = options.isTemplate
    ? directCapability(false)
    : getDirectInventoryCapability(permissions, "powerVm")
  const rename = getDirectInventoryCapability(permissions, "renameVm")
  const snapshot = options.isTemplate
    ? directCapability(false)
    : getDirectInventoryCapability(permissions, "snapshotVm")
  const rollbackSnapshot = options.isTemplate
    ? directCapability(false)
    : getDirectInventoryCapability(permissions, "rollbackSnapshotVm")
  const template =
    options.isTemplate || isLxc
      ? directCapability(false)
      : getDirectInventoryCapability(permissions, "templateVm")
  const viewSnapshots = getDirectInventoryCapability(
    permissions,
    "viewSnapshots"
  )

  const hasActionItems =
    clone.visible || migrate.visible || snapshot.visible || template.visible
  const hasEditItems =
    rename.visible || editHardware.visible || managePermissions.visible

  return {
    clone,
    console,
    delete: deleteVm,
    editHardware,
    hasActionItems,
    hasActions:
      power.visible ||
      hasActionItems ||
      hasEditItems ||
      deleteVm.visible ||
      viewSnapshots.visible ||
      console.visible,
    hasEditItems,
    managePermissions,
    migrate,
    notes,
    power,
    rename,
    snapshot,
    rollbackSnapshot,
    template,
    viewSnapshots,
  }
}

export function hasFolderActions(
  permissions: ApiTreeNodePermissions | undefined
) {
  return hasAnyDirectInventoryCapability(
    permissions,
    FOLDER_ACTION_PERMISSION_KEYS
  )
}

export function hasNodeActions(data: ApiTreeNode, canPowerFolder = false) {
  if (data.kind === "folder") {
    return getFolderCapabilities(data.permissions).hasActions || canPowerFolder
  }

  return true
}
