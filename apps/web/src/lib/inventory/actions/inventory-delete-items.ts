import type {
  MutationItemUpdate,
  MutationUnit,
} from "@/lib/mutation-progress-toast"
import type { ApiTreeNode } from "@/lib/inventory/inventory-types"
import type { ReactNode } from "react"
import { formatVmReference } from "@/lib/vms/vm-reference"
import { runMutationUnits } from "@/lib/mutation-progress-toast"

export type InventoryDeleteItem = {
  id: string
  name: string
  icon: ReactNode
  successDescription?: string
}

type DeleteFailure = { id: string; error: string }

export function getInventoryDeleteRoots(items: Array<ApiTreeNode>) {
  const covered = new Set<string>()

  function visit(node: ApiTreeNode) {
    for (const child of node.children ?? []) {
      covered.add(child.id)
      visit(child)
    }
  }

  for (const item of items) visit(item)
  return items.filter((item) => !covered.has(item.id))
}

export function visitInventoryDeleteNodes(
  roots: Array<ApiTreeNode>,
  visit: (node: ApiTreeNode) => void
) {
  function walk(node: ApiTreeNode) {
    if (node.kind === "folder") {
      visit(node)
      for (const child of node.children ?? []) walk(child)
    } else if (node.vm) {
      visit(node)
    }
  }

  for (const root of roots) walk(root)
}

// Proxmox only deletes empty pools, so guests go first and pools follow deepest-first.
export async function runInventoryDelete({
  roots,
  deleteVm,
  deleteFolder,
  report,
}: {
  roots: Array<ApiTreeNode>
  deleteVm: (id: string) => Promise<{ failed: Array<DeleteFailure> }>
  deleteFolder: (id: string) => Promise<unknown>
  report: (update: MutationItemUpdate) => void
}): Promise<{ failed: Array<DeleteFailure> }> {
  const vmUnits: Array<MutationUnit> = []
  const folders: Array<ApiTreeNode> = []
  visitInventoryDeleteNodes(roots, (node) => {
    if (node.kind === "folder") {
      folders.unshift(node)
    } else if (node.vm) {
      vmUnits.push({
        items: [
          { id: node.id, name: formatVmReference(node.vm.vmid, node.name) },
        ],
        run: () => deleteVm(node.id),
      })
    }
  })

  const vmResult = await runMutationUnits(vmUnits, report, 6)
  const failed = new Map(
    vmResult.failed.map((entry) => [entry.id, entry.error])
  )

  for (const folder of folders) {
    if (folder.children?.some((child) => failed.has(child.id))) {
      failed.set(folder.id, "Skipped because its contents were not deleted")
      report({ id: folder.id, status: "error", error: failed.get(folder.id)! })
      continue
    }
    try {
      await deleteFolder(folder.id)
      report({ id: folder.id, status: "done" })
    } catch (error) {
      const message = error instanceof Error ? error.message : "Failed"
      failed.set(folder.id, message)
      report({ id: folder.id, status: "error", error: message })
    }
  }

  return {
    failed: Array.from(failed, ([id, error]) => ({ id, error })),
  }
}
