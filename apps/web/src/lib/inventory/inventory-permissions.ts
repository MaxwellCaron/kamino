export const InventoryPermissionKeys = {
  consoleVm: "consoleVm",
  createFolder: "createFolder",
  createVm: "createVm",
  deleteFolder: "deleteFolder",
  deleteVm: "deleteVm",
  editVmHardware: "editVmHardware",
  cloneVm: "cloneVm",
  managePermissions: "managePermissions",
  moveFolder: "moveFolder",
  moveVm: "moveVm",
  migrateVm: "migrateVm",
  powerVm: "powerVm",
  renameFolder: "renameFolder",
  renameVm: "renameVm",
  viewSnapshots: "viewSnapshots",
  snapshotVm: "snapshotVm",
  rollbackSnapshotVm: "rollbackSnapshotVm",
  templateVm: "templateVm",
  view: "view",
} as const

export type InventoryPermissionKey =
  (typeof InventoryPermissionKeys)[keyof typeof InventoryPermissionKeys]
