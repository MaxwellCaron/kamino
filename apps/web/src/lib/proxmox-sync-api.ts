import { apiJson } from "@/lib/api/api-json"

export type SyncChangeKind = "add" | "remove" | "update"

export type SyncFieldChange = {
  field: string
  from: string
  to: string
}

export type SyncChange = {
  id: string
  kind: SyncChangeKind
  node: string
  vmid: number
  name: string
  guest_type: "qemu" | "lxc"
  is_template: boolean
  fields?: Array<SyncFieldChange>
  actionable: boolean
  observation_status?: "present" | "missing" | "conflict"
  last_seen_at?: string
  blockers?: Array<string>
}

export type SyncDiff = {
  adds: Array<SyncChange>
  removes: Array<SyncChange>
  updates: Array<SyncChange>
  proxmox_vm_count: number
  warning?: string
}

export type SyncSelection = {
  add_ids: Array<string>
  remove_ids: Array<string>
  update_ids: Array<string>
}

export type SyncApplyResult = {
  id: string
  kind: string
  status: "success" | "error" | "skipped"
  error?: string
}

export type SyncApplyResponse = {
  results: Array<SyncApplyResult>
  applied: number
  failed: number
  skipped: number
}

export const proxmoxSyncPreviewQueryOptions = {
  queryKey: ["proxmox", "sync", "preview"] as const,
  queryFn: (): Promise<SyncDiff> =>
    apiJson<SyncDiff>(
      "/api/v1/admin/proxmox/sync/preview",
      "fetch sync preview"
    ),
  staleTime: 0,
}

export async function applyProxmoxSync(
  selection: SyncSelection
): Promise<SyncApplyResponse> {
  return apiJson<SyncApplyResponse>(
    "/api/v1/admin/proxmox/sync/apply",
    "apply sync",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(selection),
    }
  )
}

export function buildSyncSelection(selected: Array<SyncChange>): SyncSelection {
  const selection: SyncSelection = {
    add_ids: [],
    remove_ids: [],
    update_ids: [],
  }

  for (const row of selected) {
    if (row.kind === "add") {
      selection.add_ids.push(row.id)
    } else if (row.kind === "remove") {
      selection.remove_ids.push(row.id)
    } else {
      selection.update_ids.push(row.id)
    }
  }

  return selection
}
