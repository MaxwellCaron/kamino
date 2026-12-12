import type {
  SelectedFolderItem,
  SelectedVmItem,
} from "@/lib/inventory/inventory-types"
import { FolderIcon } from "@/components/inventory/folder-icon"
import type { InventoryDeleteItem } from "@/lib/inventory/actions/inventory-delete-items"
import { VmIcon } from "@/components/vms/vm-icon"
import { formatVmReference } from "@/lib/vms/vm-reference"

export function createInventoryDeleteItems({
  folderTargets,
  vmTargets,
  getVmStatus,
}: {
  folderTargets: Array<SelectedFolderItem>
  vmTargets: Array<SelectedVmItem>
  getVmStatus: (itemId: string) => string | undefined
}): Array<InventoryDeleteItem> {
  return [
    ...folderTargets.map((folder) => ({
      id: folder.id,
      name: folder.name,
      icon: <FolderIcon />,
      successDescription: "Deleted",
    })),
    ...vmTargets.map((node) => ({
      id: node.id,
      name: formatVmReference(node.vm.vmid, node.name),
      icon: (
        <VmIcon
          status={getVmStatus(node.id)}
          isTemplate={node.vm.is_template}
          guestType={node.vm.guest_type}
        />
      ),
      successDescription: "Deleted",
    })),
  ]
}
