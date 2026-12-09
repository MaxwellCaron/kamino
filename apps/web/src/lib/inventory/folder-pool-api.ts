import { apiJson, apiVoid } from "@/lib/api/api-json"

export type FolderPoolBinding = {
  pool_id: string | null
  effective_pool_id: string
  suggested_pool_id: string
  pools: Array<string>
}

export function folderPoolQueryOptions(id: string) {
  return {
    queryKey: ["inventory", "folder-pool", id] as const,
    queryFn: () =>
      apiJson<FolderPoolBinding>(
        `/api/v1/inventory/folders/${id}/proxmox-pool`,
        "load folder pool"
      ),
  }
}

export function saveFolderPool(id: string, pool: string, create: boolean) {
  const path = `/api/v1/inventory/folders/${id}`
  if (create) {
    return apiVoid(`${path}/ensure-proxmox-pool`, "create and bind pool", {
      method: "POST",
    })
  }
  return apiVoid(`${path}/proxmox-pool`, "save folder pool", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ pool_id: pool }),
  })
}
