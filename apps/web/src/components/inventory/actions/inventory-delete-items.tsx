import type { ApiTreeNode } from "@/lib/inventory/inventory-types"
import { FolderIcon } from "@/components/inventory/folder-icon"
import type { InventoryDeleteItem } from "@/lib/inventory/actions/inventory-delete-items"
import { VmIcon } from "@/components/vms/vm-icon"
import { formatVmReference } from "@/lib/vms/vm-reference"
import { visitInventoryDeleteNodes } from "@/lib/inventory/actions/inventory-delete-items"

export function createInventoryDeleteItems({
  roots,
  getVmStatus,
}: {
  roots: Array<ApiTreeNode>
  getVmStatus: (node: ApiTreeNode) => string | undefined
}): Array<InventoryDeleteItem> {
  const items: Array<InventoryDeleteItem> = []

  visitInventoryDeleteNodes(roots, (node) => {
    items.push(
      node.vm
        ? {
            id: node.id,
            name: formatVmReference(node.vm.vmid, node.name),
            icon: (
              <VmIcon
                status={getVmStatus(node)}
                isTemplate={node.vm.is_template}
                guestType={node.vm.guest_type}
              />
            ),
            successDescription: "Deleted",
          }
        : {
            id: node.id,
            name: node.name,
            icon: <FolderIcon />,
            successDescription: "Deleted",
          }
    )
  })

  return items
}
