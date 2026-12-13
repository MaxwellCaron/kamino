import type { ApiInventoryItem, ApiTreeNode } from "./inventory-types"
import type { InventoryAcl, InventoryAclEdit } from "./acl"
import { apiJson, apiVoid } from "@/lib/api/api-json"
import { inventoryTreeFixtureVmCount } from "./dev/inventory-tree-fixture-config"
import { shouldRetryApiQuery } from "@/lib/api/api-error"

let inventoryTreeFixtureCache: Array<ApiTreeNode> | null = null

async function fetchInventoryTree(): Promise<Array<ApiTreeNode>> {
  if (import.meta.env.DEV && inventoryTreeFixtureVmCount !== null) {
    if (inventoryTreeFixtureCache) {
      return inventoryTreeFixtureCache
    }

    const { createInventoryTreeFixture } =
      await import("./dev/inventory-tree-fixture")
    inventoryTreeFixtureCache = createInventoryTreeFixture(
      inventoryTreeFixtureVmCount
    )
    return inventoryTreeFixtureCache
  }

  return apiJson<Array<ApiTreeNode>>(
    "/api/v1/inventory/tree",
    "fetch inventory"
  )
}

export const inventoryTreeQueryOptions = {
  queryKey: ["inventory", "tree"] as const,
  queryFn: fetchInventoryTree,
  refetchInterval: 30_000,
}

export function inventoryItemQueryOptions(itemId: string) {
  return {
    queryKey: ["inventory", "item", itemId] as const,
    queryFn: (): Promise<ApiInventoryItem> =>
      apiJson<ApiInventoryItem>(
        `/api/v1/inventory/items/${itemId}`,
        "fetch inventory item"
      ),
    enabled: !!itemId,
    retry: shouldRetryApiQuery,
  }
}

export function seedInventoryItemCache(
  queryClient: {
    setQueryData: <T>(queryKey: ReadonlyArray<unknown>, updater: T) => void
  },
  itemId: string,
  item: ApiInventoryItem
) {
  queryClient.setQueryData(inventoryItemQueryOptions(itemId).queryKey, item)
}

export function inventoryAclQueryOptions(itemId: string) {
  return {
    queryKey: ["inventory", itemId, "acl"] as const,
    queryFn: (): Promise<InventoryAcl> =>
      apiJson<InventoryAcl>(
        `/api/v1/inventory/items/${itemId}/acl`,
        "fetch inventory ACL"
      ),
    enabled: !!itemId,
  }
}

export function effectiveAclQueryOptions(itemId: string, userid: string) {
  return {
    queryKey: ["inventory", itemId, "acl", "effective", userid] as const,
    queryFn: () =>
      apiJson<Record<string, number>>(
        `/api/v1/inventory/items/${itemId}/acl?userid=${encodeURIComponent(userid)}`,
        "fetch effective Proxmox permissions"
      ),
    retry: false,
  }
}

export async function updateInventoryAcl({
  itemId,
  edit,
}: {
  itemId: string
  edit: InventoryAclEdit
}): Promise<void> {
  await apiVoid(
    `/api/v1/inventory/items/${itemId}/acl`,
    "update Proxmox permissions",
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(edit),
    }
  )
}

export async function moveInventoryItems(params: {
  itemIds: Array<string>
  parentId: string
}): Promise<void> {
  await apiVoid("/api/v1/inventory/move/bulk", "move inventory items", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      item_ids: params.itemIds,
      parent_id: params.parentId,
    }),
  })
}

export async function createFolder(params: {
  parentId: string
  name: string
}): Promise<void> {
  await apiVoid("/api/v1/inventory/folders", "create folder", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      parent_id: params.parentId,
      name: params.name,
    }),
  })
}

export async function renameFolder(params: {
  id: string
  name: string
  description?: string
}): Promise<void> {
  await apiVoid(
    `/api/v1/inventory/folders/${params.id}/rename`,
    "update pool description",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        name: params.name,
        description: params.description ?? "",
      }),
    }
  )
}

export async function updateFolderVmLimit(params: {
  id: string
  vmLimit: number | null
}): Promise<void> {
  await apiVoid(
    `/api/v1/inventory/folders/${params.id}/vm-limit`,
    "update folder VM limit",
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ vm_limit: params.vmLimit }),
    }
  )
}

export async function deleteFolder(params: { id: string }): Promise<void> {
  await apiVoid(`/api/v1/inventory/folders/${params.id}`, "delete folder", {
    method: "DELETE",
  })
}
