import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { ApiTreeNode } from "../../../lib/inventory/inventory-types"
import { InventoryPermissionKeys } from "../../../lib/inventory/inventory-permissions"
import { InventoryTreeProvider } from "./inventory-tree-provider"
import { useInventoryTreeViewContext } from "@/hooks/inventory/tree/use-inventory-tree-context"

const folder: ApiTreeNode = {
  id: "folder-1",
  name: "Folder",
  kind: "folder",
  permissions: [InventoryPermissionKeys.view],
}

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => vi.fn(),
  useParams: () => ({}),
}))

const { favorites } = vi.hoisted(() => ({
  favorites: { favoriteIds: new Set<string>(), toggleFavorite: () => {} },
}))

vi.mock("../../../hooks/inventory/use-inventory-favorites", () => ({
  useInventoryFavorites: () => favorites,
}))

vi.mock("../../../hooks/inventory/use-inventory-actions", () => ({
  useMoveInventoryItems: () => ({ mutateAsync: vi.fn() }),
}))

function ExpansionConsumer() {
  const { tree, expandedItemIds, expandAll, collapseAll } =
    useInventoryTreeViewContext()

  return (
    <>
      <output data-testid="expanded-items">{expandedItemIds.join(",")}</output>
      <output data-testid="visible-items">
        {tree
          .getItems()
          .map((item) => item.getItemName())
          .join(",")}
      </output>
      <output data-testid="draggable-items">
        {tree
          .getItems()
          .filter((item) => tree.getConfig().canDrag?.([item]))
          .map((item) => item.getItemName())
          .join(",")}
      </output>
      <output data-testid="drop-targets">
        {tree
          .getItems()
          .filter((item) => tree.getConfig().canDrop?.([], { item }))
          .map((item) => item.getItemName())
          .join(",")}
      </output>
      <button
        type="button"
        onClick={() => {
          const item = tree.getItemInstance(folder.id)
          if (item.isExpanded()) item.collapse()
          else item.expand()
        }}
      >
        Toggle folder
      </button>
      <button type="button" onClick={expandAll}>
        Expand all
      </button>
      <button type="button" onClick={collapseAll}>
        Collapse all
      </button>
    </>
  )
}

function renderInventoryTree() {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 0, staleTime: Infinity },
    },
  })
  queryClient.setQueryData(["inventory", "tree"], [folder])
  queryClient.setQueryData(["vms", "status"], {})

  render(
    <QueryClientProvider client={queryClient}>
      <InventoryTreeProvider>
        <ExpansionConsumer />
      </InventoryTreeProvider>
    </QueryClientProvider>
  )
  return queryClient
}

describe("inventory tree expansion", () => {
  beforeEach(() => localStorage.clear())

  it("publishes folder expansion changes to view consumers immediately", async () => {
    renderInventoryTree()

    const expandedItems = screen.getByTestId("expanded-items")
    await waitFor(() => expect(expandedItems).toHaveTextContent(folder.id))

    fireEvent.click(screen.getByRole("button", { name: "Toggle folder" }))
    await waitFor(() => expect(expandedItems).not.toHaveTextContent(folder.id))

    fireEvent.click(screen.getByRole("button", { name: "Expand all" }))
    await waitFor(() => expect(expandedItems).toHaveTextContent(folder.id))

    fireEvent.click(screen.getByRole("button", { name: "Collapse all" }))
    await waitFor(() => expect(expandedItems).toBeEmptyDOMElement())
  })

  it("shows items added by a tree refetch", async () => {
    const queryClient = renderInventoryTree()
    const visibleItems = screen.getByTestId("visible-items")
    await waitFor(() => expect(visibleItems).toHaveTextContent("Folder"))

    act(() => {
      queryClient.setQueryData(
        ["inventory", "tree"],
        [
          {
            ...folder,
            children: [
              {
                id: "folder-2",
                name: "New Folder",
                kind: "folder",
                permissions: [InventoryPermissionKeys.view],
              },
            ],
          },
        ]
      )
    })

    await waitFor(() =>
      expect(visibleItems).toHaveTextContent("Folder,New Folder")
    )
  })

  it("only moves items the user can move into pools they can allocate", async () => {
    const queryClient = renderInventoryTree()
    act(() => {
      queryClient.setQueryData(
        ["inventory", "tree"],
        [
          {
            ...folder,
            permissions: [InventoryPermissionKeys.moveVm],
            children: [
              {
                id: "vm-1",
                name: "Guest",
                kind: "vm",
                permissions: [InventoryPermissionKeys.moveVm],
              },
              {
                id: "vm-2",
                name: "Locked",
                kind: "vm",
                permissions: [InventoryPermissionKeys.view],
              },
              {
                id: "folder-2",
                name: "Read Only",
                kind: "folder",
                permissions: [InventoryPermissionKeys.view],
              },
              {
                id: "folder-3",
                name: "Movable",
                kind: "folder",
                permissions: [
                  InventoryPermissionKeys.moveFolder,
                  InventoryPermissionKeys.moveVm,
                ],
              },
            ],
          },
        ]
      )
    })

    await waitFor(() =>
      expect(screen.getByTestId("visible-items")).toHaveTextContent(
        "Folder,Guest,Locked,Read Only,Movable"
      )
    )
    expect(screen.getByTestId("draggable-items")).toHaveTextContent(
      /^Guest,Movable$/
    )
    expect(screen.getByTestId("drop-targets")).toHaveTextContent(
      /^Folder,Movable$/
    )
  })
})
