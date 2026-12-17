import type {
  DragTarget,
  ItemInstance,
  TreeInstance,
} from "@headless-tree/core"
import { TREE_INDENT, VIRTUAL_ROOT } from "../../../lib/inventory/constants"
import {
  dragAndDropFeature,
  expandAllFeature,
  selectionFeature,
  syncDataLoaderFeature,
} from "@headless-tree/core"
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react"
import type { ApiTreeNode } from "../../../lib/inventory/inventory-types"
import { formatToastError } from "@/lib/format"
import { hasDirectInventoryCapability } from "@/lib/inventory/inventory-capabilities"
import { toast } from "sonner"
import { useTree } from "@headless-tree/react"

interface UseInventoryHeadlessTreeOptions {
  children: Map<string, Array<string>>
  items: Map<string, ApiTreeNode>
  folderIds: Array<string>
  isReadOnly?: boolean
  isSearchActive?: boolean
  searchExpandedItemIds?: Array<string>
  parentIds: Map<string, string>
  onMove: (itemIds: Array<string>, parentId: string) => void
  onPrimaryAction: (itemId: string, data: ApiTreeNode) => void
  selectedItemIds: Array<string>
  setSelectedItemIds: (
    updater: Array<string> | ((prev: Array<string>) => Array<string>)
  ) => void
}

interface SelectionDataRef {
  selectUpToAnchorId?: string | null
}

const STORAGE_KEY = "kamino-inventory-expanded:v1"
const NO_SEARCH_EXPANDED_ITEMS: Array<string> = []

function folderIdsKey(folderIds: Array<string>) {
  return folderIds.join("\0")
}

function expandedItemsEqual(
  left: Array<string>,
  right: Array<string>
): boolean {
  return (
    left.length === right.length &&
    left.every((itemId, index) => itemId === right[index])
  )
}

function updateExpandedItems(
  tree: TreeInstance<ApiTreeNode>,
  nextExpandedItems: Array<string>
) {
  tree.applySubStateUpdate("expandedItems", nextExpandedItems)
  tree.rebuildTree()
}

function canMoveItem(item: ItemInstance<ApiTreeNode>) {
  const data = item.getItemData()
  return hasDirectInventoryCapability(
    data.permissions,
    data.kind === "folder" ? "moveFolder" : "moveVm"
  )
}

function getTopLevelDraggedItemIds(
  draggedItems: Array<ItemInstance<ApiTreeNode>>
): Array<string> {
  return draggedItems
    .filter(
      (draggedItem) =>
        !draggedItems.some((candidate) =>
          draggedItem.isDescendentOf(candidate.getId())
        )
    )
    .map((item) => item.getId())
}

export function useInventoryHeadlessTree({
  children,
  items,
  folderIds,
  isReadOnly = false,
  isSearchActive = false,
  searchExpandedItemIds = NO_SEARCH_EXPANDED_ITEMS,
  parentIds,
  onMove,
  onPrimaryAction,
  selectedItemIds,
  setSelectedItemIds,
}: UseInventoryHeadlessTreeOptions) {
  const scrollToItemHandlerRef = useRef<((itemId: string) => void) | null>(null)
  const previousItemsRef = useRef(items)
  const [treeRevision, setTreeRevision] = useState(0)

  const [expandedItems, setExpandedItems] = useState<Array<string>>(() => {
    if (typeof window === "undefined") return []
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved) {
      try {
        return JSON.parse(saved)
      } catch {
        return folderIds
      }
    }
    return folderIds
  })

  const preSearchExpandedRef = useRef<Array<string> | null>(null)
  const effectiveExpandedItems = isSearchActive
    ? searchExpandedItemIds
    : expandedItems

  const handleExpandedChange = useCallback(
    (updater: Array<string> | ((prev: Array<string>) => Array<string>)) => {
      if (isSearchActive) {
        return
      }

      setExpandedItems((prev) => {
        const next = typeof updater === "function" ? updater(prev) : updater

        if (expandedItemsEqual(next, prev)) {
          return prev
        }

        return next
      })
    },
    [isSearchActive]
  )

  useEffect(() => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(expandedItems))
  }, [expandedItems])

  useLayoutEffect(() => {
    if (isSearchActive) {
      if (preSearchExpandedRef.current === null) {
        preSearchExpandedRef.current = expandedItems
      }
      return
    }

    if (preSearchExpandedRef.current === null) {
      return
    }

    const snapshot = preSearchExpandedRef.current
    preSearchExpandedRef.current = null

    if (expandedItemsEqual(snapshot, expandedItems)) {
      return
    }

    setExpandedItems(snapshot)
  }, [expandedItems, isSearchActive])

  const handleDrop = useCallback(
    (
      draggedItems: Array<ItemInstance<ApiTreeNode>>,
      target: DragTarget<ApiTreeNode>
    ) => {
      const targetParentId = target.item.getId()
      const draggedIds = getTopLevelDraggedItemIds(draggedItems).filter(
        (draggedId) => parentIds.get(draggedId) !== targetParentId
      )

      if (draggedIds.length === 0) {
        return
      }

      onMove(draggedIds, targetParentId)
    },
    [onMove, parentIds]
  )

  const tree = useTree<ApiTreeNode>({
    rootItemId: VIRTUAL_ROOT.id,
    getItemName: (item) => item.getItemData().name,
    isItemFolder: (item) => item.getItemData().kind === "folder",
    dataLoader: {
      getItem: (itemId) => {
        const item = items.get(itemId) ?? previousItemsRef.current.get(itemId)

        if (!item) {
          throw new Error(`Inventory tree item "${itemId}" is unavailable`)
        }

        return item
      },
      getChildren: (itemId) => children.get(itemId) ?? [],
    },
    features: [
      syncDataLoaderFeature,
      selectionFeature,
      dragAndDropFeature,
      expandAllFeature,
    ],
    indent: TREE_INDENT,
    canReorder: false,
    canDrag: (draggedItems) =>
      !isReadOnly && draggedItems.length > 0 && draggedItems.every(canMoveItem),
    canDrop: (_items, target) => {
      const data = target.item.getItemData()
      return (
        data.kind === "folder" &&
        hasDirectInventoryCapability(data.permissions, "moveVm")
      )
    },
    onDrop: (draggedItems, target) => {
      try {
        handleDrop(draggedItems, target)
      } catch (error) {
        toast.error(formatToastError(error, "Move failed"))
      }
    },
    onPrimaryAction: (item) => {
      const data = item.getItemData()
      onPrimaryAction(item.getId(), data)
    },
    scrollToItem: (item) => {
      scrollToItemHandlerRef.current?.(item.getId())
    },
    state: {
      expandedItems: effectiveExpandedItems,
      selectedItems: selectedItemIds,
    },
    // Rebuilds run after consumers render and reuse the same state object.
    setState: () => setTreeRevision((revision) => revision + 1),
    setExpandedItems: handleExpandedChange,
    setSelectedItems: (updater) => {
      setSelectedItemIds((prev) =>
        typeof updater === "function" ? updater(prev) : updater
      )
    },
  })

  const childrenKeyRef = useRef("")
  useLayoutEffect(() => {
    const key = JSON.stringify([...children.entries()])
    if (key !== childrenKeyRef.current) {
      childrenKeyRef.current = key
      tree.rebuildTree()
    }

    previousItemsRef.current = items
  }, [children, items, tree])

  const appliedDefaultFolderIdsRef = useRef<string | null>(null)
  useLayoutEffect(() => {
    if (typeof window === "undefined") return

    const nextKey = folderIdsKey(folderIds)
    if (
      folderIds.length === 0 ||
      localStorage.getItem(STORAGE_KEY) ||
      appliedDefaultFolderIdsRef.current === nextKey
    ) {
      return
    }

    appliedDefaultFolderIdsRef.current = nextKey
    updateExpandedItems(tree, folderIds)
  }, [folderIds, tree])

  const selectionDataRef = tree.getDataRef<SelectionDataRef>()
  useLayoutEffect(() => {
    const anchorId = selectionDataRef.current.selectUpToAnchorId

    if (anchorId && !items.has(anchorId)) {
      selectionDataRef.current.selectUpToAnchorId = null
    } else if (selectedItemIds.length === 0) {
      selectionDataRef.current.selectUpToAnchorId = null
    } else if (
      selectedItemIds.length === 1 &&
      items.has(selectedItemIds[0]) &&
      anchorId !== selectedItemIds[0]
    ) {
      selectionDataRef.current.selectUpToAnchorId = selectedItemIds[0]
    }
  }, [items, selectedItemIds, selectionDataRef])

  const expandAll = useCallback(() => {
    if (isSearchActive) {
      return
    }

    handleExpandedChange(folderIds)
  }, [folderIds, handleExpandedChange, isSearchActive])

  const collapseAll = useCallback(() => {
    if (isSearchActive) {
      return
    }

    handleExpandedChange([])
  }, [handleExpandedChange, isSearchActive])

  const revealItem = useCallback(
    async (itemId: string) => {
      if (!items.has(itemId)) return

      const ancestorIds: Array<string> = []
      let parentId = parentIds.get(itemId)

      while (parentId && parentId !== VIRTUAL_ROOT.id) {
        ancestorIds.unshift(parentId)
        parentId = parentIds.get(parentId)
      }

      for (const ancestorId of ancestorIds) {
        const ancestor = tree.getItemInstance(ancestorId)
        if (!ancestor.isExpanded()) {
          ancestor.expand()
        }
      }

      if (scrollToItemHandlerRef.current) {
        scrollToItemHandlerRef.current(itemId)
        return
      }

      await tree
        .getItemInstance(itemId)
        .scrollTo({ block: "center", inline: "nearest" })
    },
    [items, parentIds, tree]
  )

  return {
    tree,
    treeRevision,
    expandAll,
    collapseAll,
    revealItem,
    scrollToItemHandlerRef,
  }
}
