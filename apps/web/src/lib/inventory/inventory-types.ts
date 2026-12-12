import type { InventoryPermissionKey } from "./inventory-permissions"

export type ApiTreeNodeVM = {
  node: string
  vmid: number
  guest_type: "qemu" | "lxc"
  observation_status?: "present" | "missing" | "conflict"
  last_seen_at?: string
  observed_pool_id?: string
  is_template: boolean
  notes?: string | null
  cpu_count?: number
  memory_mb?: number
  disk_gb?: number
  addresses?: Array<ApiInventoryVmAddress>
}

export type ApiInventoryVmAddress = {
  label: "WAN" | "DMZ" | "LAN"
  address: string
  device: string
}

export type ApiTreeNodePermissions = ReadonlyArray<InventoryPermissionKey>

export type ApiTreeNode = {
  id: string
  name: string
  kind: "folder" | "vm"
  description?: string | null
  direct_vm_limit?: number | null
  effective_vm_limit?: number | null
  vm_count?: number | null
  permissions: ApiTreeNodePermissions
  children?: Array<ApiTreeNode>
  vm?: ApiTreeNodeVM
}

export type SelectedVmItem = ApiTreeNode & {
  kind: "vm"
  vm: NonNullable<ApiTreeNode["vm"]>
}

export type SelectedFolderItem = ApiTreeNode & {
  kind: "folder"
}

export type ApiInventoryItem = {
  id: string
  parent_id: string | null
  kind: "folder" | "vm"
  name: string
  description?: string | null
  inherit_permissions: boolean
  direct_vm_limit?: number | null
  effective_vm_limit?: number | null
  vm_count?: number | null
  permissions: ApiTreeNodePermissions
  vm?: ApiTreeNodeVM
}

export type ApiVmMutationResult = {
  vmid: number
  item_id: string
  item: ApiInventoryItem
}

export type InventoryPermissionsDialogProps = {
  itemId: string
  itemKind: ApiTreeNode["kind"]
  itemName: string
  itemVmid?: number
  onOpenChange: (open: boolean) => void
  open: boolean
}


export type PrincipalOption = {
  description: string
  id: string
  label: string
  type: "group" | "user"
}
