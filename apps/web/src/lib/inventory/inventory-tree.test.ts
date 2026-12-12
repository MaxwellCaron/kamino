import { describe, expect, it } from "vitest"
import { InventoryPermissionKeys } from "./inventory-permissions"
import type { ApiTreeNode } from "./inventory-types"
import { getInventoryFolderOptions } from "./inventory-tree"

function folderNode(
  id: string,
  name: string,
  permissions: ApiTreeNode["permissions"],
  children: Array<ApiTreeNode> = []
): ApiTreeNode {
  return {
    id,
    name,
    kind: "folder",
    permissions,
    children,
  }
}

const viewAndCreatePermissions =
  [InventoryPermissionKeys.view, InventoryPermissionKeys.createVm]
const viewOnlyPermissions = [InventoryPermissionKeys.view]

const tree: Array<ApiTreeNode> = [
  folderNode("root", "Inventory", [], [
    folderNode("folder-b", "Bravo", viewOnlyPermissions),
    folderNode("folder-a", "Alpha", viewAndCreatePermissions),
    folderNode("nested-root", "Nested", viewAndCreatePermissions, [
      folderNode("folder-c", "Charlie", viewAndCreatePermissions),
    ]),
  ]),
]

describe("getInventoryFolderOptions", () => {
  it("returns visible folders sorted by full path, excluding the inventory root", () => {
    const options = getInventoryFolderOptions(tree)
    const labels = options.map((option) => option.label)

    expect(labels).toEqual(["Alpha", "Bravo", "Nested", "Nested / Charlie"])
  })

  it("filters to Create VM folders when requested", () => {
    const options = getInventoryFolderOptions(
      tree,
      InventoryPermissionKeys.createVm
    )
    const labels = options.map((option) => option.label)

    expect(labels).toEqual(["Alpha", "Nested", "Nested / Charlie"])
    expect(labels).not.toContain("Bravo")
  })
})
