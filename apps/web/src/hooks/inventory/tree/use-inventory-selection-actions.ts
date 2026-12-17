import type {
  ApiTreeNode,
  SelectedFolderItem,
  SelectedVmItem,
} from "../../../lib/inventory/inventory-types"
import {
  collectPowerVmTargets,
  createInventoryPowerActionToastOptions,
} from "@/lib/inventory/actions/inventory-power-actions"
import {
  getInventoryDeleteRoots,
  runInventoryDelete,
} from "@/lib/inventory/actions/inventory-delete-items"
import { useConvertToTemplate, useDeleteVM } from "@/hooks/vms/use-vm-actions"
import {
  useInventoryTreeDataContext,
  useInventoryTreeViewContext,
} from "@/hooks/inventory/tree/use-inventory-tree-context"
import { createInventoryDeleteItems } from "@/components/inventory/actions/inventory-delete-items"
import { formatVmReference } from "@/lib/vms/vm-reference"
import { getVmSelectionLabel } from "../../../lib/inventory/tree/inventory-selection-action-bar-utils"
import { hasDirectInventoryCapability } from "../../../lib/inventory/inventory-capabilities"
import { showUnitMutationToast } from "@/components/feedback/mutation-progress-toast"
import { useDeleteFolder } from "../use-inventory-actions"
import { useInventoryDialogs } from "@/hooks/inventory/use-inventory-dialogs"
import { useQueryClient } from "@tanstack/react-query"

export function useInventorySelectionActions() {
  const { getItemData, getStatus } = useInventoryTreeDataContext()
  const { clearSelection, replaceSelection, selectedItemIds } =
    useInventoryTreeViewContext()
  const { openConfirm, openMigrateVm } = useInventoryDialogs()
  const queryClient = useQueryClient()
  const deleteVm = useDeleteVM()
  const deleteFolder = useDeleteFolder()
  const convertToTemplate = useConvertToTemplate()

  const selectedItems = selectedItemIds
    .map((itemId) => getItemData(itemId))
    .filter((item): item is ApiTreeNode => item !== undefined)
  const selectedVmItems = selectedItems.filter(
    (item): item is SelectedVmItem =>
      item.kind === "vm" && item.vm !== undefined
  )
  const selectedFolderItems = selectedItems.filter(
    (item): item is SelectedFolderItem => item.kind === "folder"
  )

  const hasSelectedFolders = selectedFolderItems.length > 0
  const anySelectedTemplate = selectedVmItems.some(
    (item) => item.vm.is_template
  )

  const powerVmTargets = new Map<string, SelectedVmItem>()
  for (const item of selectedVmItems) {
    if (!item.vm.is_template) {
      powerVmTargets.set(item.id, item)
    }
  }
  for (const folder of selectedFolderItems) {
    collectPowerVmTargets(folder, powerVmTargets)
  }

  const powerVmItems = Array.from(powerVmTargets.values())
  const powerSelectionLabel = getVmSelectionLabel(powerVmItems)
  const templateSelectionLabel = getVmSelectionLabel(selectedVmItems)

  const deleteRoots = getInventoryDeleteRoots([
    ...selectedFolderItems,
    ...selectedVmItems,
  ])
  const deleteItems = createInventoryDeleteItems({
    roots: deleteRoots,
    getVmStatus: (node) => getStatus(node.id),
  })

  const canDelete =
    deleteRoots.length > 0 &&
    deleteRoots.every((item) =>
      hasDirectInventoryCapability(
        item.permissions,
        item.kind === "folder" ? "deleteFolder" : "deleteVm"
      )
    )
  const canPower =
    powerVmItems.length > 0 &&
    powerVmItems.every((item) =>
      hasDirectInventoryCapability(item.permissions, "powerVm")
    )
  const canTemplate =
    !hasSelectedFolders &&
    !anySelectedTemplate &&
    selectedVmItems.every((item) =>
      hasDirectInventoryCapability(item.permissions, "templateVm")
    )
  const canMigrate =
    !hasSelectedFolders &&
    !anySelectedTemplate &&
    selectedVmItems.length > 0 &&
    selectedVmItems.every(
      (item) =>
        item.vm.guest_type === "qemu" &&
        hasDirectInventoryCapability(item.permissions, "migrateVm")
    )

  const open =
    selectedItemIds.length > 1 &&
    selectedItems.length === selectedItemIds.length

  function runPowerAction(action: "start" | "shutdown" | "reboot" | "stop") {
    const toastOptions = createInventoryPowerActionToastOptions({
      queryClient,
      action,
      targets: powerVmItems,
      onSettled: (result) => {
        if (result.failed.length === 0) {
          clearSelection()
        } else {
          replaceSelection(result.failed.map((failure) => failure.id))
        }
      },
    })
    if (toastOptions) showUnitMutationToast(toastOptions)
  }

  function openMigrateAction() {
    openMigrateVm({
      items: selectedVmItems.map((item) => ({
        id: item.id,
        name: item.name,
        node: item.vm.node,
        vmid: item.vm.vmid,
      })),
      onSettled: (failedItemIds) => {
        if (failedItemIds.length === 0) {
          clearSelection()
        } else {
          replaceSelection(failedItemIds)
        }
      },
    })
  }

  function runTemplateAction() {
    const targetItemIds: Array<string> = []
    const targetItems: Array<{
      id: string
      name: string
      successDescription: string
    }> = []
    for (const item of selectedVmItems) {
      if (item.vm.is_template) continue
      targetItemIds.push(item.id)
      targetItems.push({
        id: item.id,
        name: formatVmReference(item.vm.vmid, item.name),
        successDescription: "Converted to template",
      })
    }

    if (targetItemIds.length === 0) {
      return
    }

    showUnitMutationToast({
      title: `Converting ${targetItemIds.length} VM${targetItemIds.length === 1 ? "" : "s"} to templates`,
      units: targetItems.map((item) => ({
        items: [item],
        run: async () => {
          const result = await convertToTemplate.mutateAsync({
            itemIds: [item.id],
          })
          return { failed: result.failed }
        },
      })),
      onSettled: (result) => {
        if (result.failed.length === 0) {
          clearSelection()
        } else {
          replaceSelection(result.failed.map((failure) => failure.id))
        }
      },
    })
  }

  function runDeleteAction() {
    if (deleteItems.length === 0) {
      return
    }

    showUnitMutationToast({
      title: `Deleting ${deleteItems.length} item${deleteItems.length === 1 ? "" : "s"}`,
      units: [
        {
          items: deleteItems.map(({ id, name, successDescription }) => ({
            id,
            name,
            successDescription,
          })),
          run: (report) =>
            runInventoryDelete({
              roots: deleteRoots,
              deleteVm: (id) => deleteVm.mutateAsync({ itemIds: [id] }),
              deleteFolder: (id) => deleteFolder.mutateAsync({ id }),
              report,
            }),
        },
      ],
      onSettled: (result) => {
        const failedIds = new Set(result.failed.map((item) => item.id))
        const failedRootIds = deleteRoots
          .filter((item) => failedIds.has(item.id))
          .map((item) => item.id)
        if (failedRootIds.length === 0) {
          clearSelection()
        } else {
          replaceSelection(failedRootIds)
        }
      },
    })
  }

  return {
    canDelete,
    canMigrate,
    canPower,
    canTemplate,
    clearSelection,
    deleteItems,
    getStatus,
    open,
    openConfirm,
    openMigrateAction,
    powerSelectionLabel,
    powerVmItems,
    runDeleteAction,
    runPowerAction,
    runTemplateAction,
    selectedItems,
    selectedVmItems,
    templateSelectionLabel,
  }
}
