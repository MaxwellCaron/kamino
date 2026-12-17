import { beforeEach, describe, expect, it, vi } from "vitest"
import { fireEvent, screen, waitFor, within } from "@testing-library/react"
import { AdminDashboardPage } from "@/components/admin/admin-dashboard-page"
import type { ApiClusterUsageHistoryResponse } from "@/lib/admin/admin-metrics-api"
import type { ApiStorage } from "@/lib/vms/vm-types"
import { renderWithQueryClient } from "@/test/test-utils"

type MockUsageAreaChartProps = {
  isLoading?: boolean
  label: string
  total: number
  used: number
}

const {
  mockUsersQueryFn,
  mockGroupsQueryFn,
  mockInventoryTreeQueryFn,
  mockNodesQueryFn,
  mockStoragesQueryFn,
  mockClusterHistoryQueryFn,
} = vi.hoisted(() => ({
  mockUsersQueryFn: vi.fn(),
  mockGroupsQueryFn: vi.fn(),
  mockInventoryTreeQueryFn: vi.fn(),
  mockNodesQueryFn: vi.fn(),
  mockStoragesQueryFn: vi.fn(),
  mockClusterHistoryQueryFn: vi.fn(),
}))

vi.mock("@/lib/principals/principals-api", () => ({
  usersQueryOptions: {
    queryKey: ["principals", "users"],
    queryFn: mockUsersQueryFn,
  },
  groupsQueryOptions: {
    queryKey: ["principals", "groups"],
    queryFn: mockGroupsQueryFn,
  },
}))

vi.mock("@/lib/inventory/inventory-api", () => ({
  inventoryTreeQueryOptions: {
    queryKey: ["inventory", "tree"],
    queryFn: mockInventoryTreeQueryFn,
  },
}))

vi.mock("@/lib/vms/proxmox-options-api", () => ({
  nodesQueryOptions: {
    queryKey: ["proxmox", "nodes"],
    queryFn: mockNodesQueryFn,
  },
  storagesQueryOptions: (node: string) => ({
    queryKey: ["proxmox", "storages", node],
    queryFn: () => mockStoragesQueryFn(node),
  }),
}))

vi.mock("@/lib/admin/admin-metrics-api", () => ({
  clusterUsageHistoryQueryOptions: (timeframe: string) => ({
    queryKey: ["proxmox", "cluster", "usage-history", timeframe],
    queryFn: mockClusterHistoryQueryFn,
  }),
}))

const { openCreateFolder, openCreateVm } = vi.hoisted(() => ({
  openCreateFolder: vi.fn(),
  openCreateVm: vi.fn(),
}))

vi.mock("@/hooks/inventory/use-inventory-dialogs", () => ({
  useInventoryDialogs: () => ({ openCreateFolder, openCreateVm }),
}))

vi.mock("@/lib/sdn/sdn-api", () => ({
  vnetsQueryOptions: {
    queryKey: ["sdn", "vnets"],
    queryFn: () => [{ vnet: "test" }],
  },
}))

vi.mock("@/lib/pods/publish-pod-api", () => ({
  publishedPodsQueryOptions: {
    queryKey: ["pods", "published"],
    queryFn: () => [
      { status: "listed", clone_count: 3 },
      { status: "unlisted", clone_count: 0 },
    ],
  },
}))

vi.mock("@/components/sdn/vnet-dialog", () => ({
  VNetDialog: ({ open }: { open: boolean }) =>
    open && <div role="dialog" aria-label="Create VNets" />,
}))

vi.mock("@tanstack/react-router", () => ({
  Link: ({ to, children }: { to: string; children: React.ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

vi.mock("@/components/admin/admin-dashboard-principals-cards", () => ({
  AdminDashboardPrincipalsCards: () => null,
}))

vi.mock("@/components/admin/usage-charts", () => ({
  UsageAreaChart: ({
    isLoading = false,
    label,
    total,
    used,
  }: MockUsageAreaChartProps) => (
    <div
      data-loading={String(isLoading)}
      data-testid={`usage-${label.toLowerCase()}`}
    >
      {used} / {total}
    </div>
  ),
}))

vi.mock("@/components/admin/admin-node-table", () => ({
  AdminNodeTable: () => null,
}))

vi.mock("@/components/admin/admin-shared-storage-table", () => ({
  AdminSharedStorageTable: () => null,
}))

function createDeferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

function resolveAdminDefaults() {
  mockUsersQueryFn.mockResolvedValue([])
  mockGroupsQueryFn.mockResolvedValue([])
  mockInventoryTreeQueryFn.mockResolvedValue([])
  mockNodesQueryFn.mockResolvedValue([
    {
      node: "pve-1",
      status: "online",
      cpu: 0.1,
      maxcpu: 8,
      mem: 1,
      maxmem: 16,
    },
  ])
  mockStoragesQueryFn.mockResolvedValue([])
  mockClusterHistoryQueryFn.mockResolvedValue({
    points: [],
    nodes: [],
    shared_storages: [],
  })
}

describe("AdminDashboardPage", () => {
  beforeEach(() => {
    mockUsersQueryFn.mockReset()
    mockGroupsQueryFn.mockReset()
    mockInventoryTreeQueryFn.mockReset()
    mockNodesQueryFn.mockReset()
    mockStoragesQueryFn.mockReset()
    mockClusterHistoryQueryFn.mockReset()
    resolveAdminDefaults()
  })

  it("shows resource counts with their create actions", async () => {
    mockInventoryTreeQueryFn.mockResolvedValue([
      {
        id: "root",
        kind: "folder",
        permissions: ["createFolder"],
        children: [
          { kind: "vm", vm: { is_template: true } },
          { kind: "vm", vm: { is_template: false } },
        ],
      },
    ])
    renderWithQueryClient(<AdminDashboardPage />)

    const cards = await screen.findAllByRole("group")
    expect(cards.map((card) => card.getAttribute("aria-label"))).toEqual([
      "Users",
      "Groups",
      "Folders",
      "VMs",
      "VNets",
      "Pods",
    ])
    await waitFor(() =>
      expect(within(cards[5]).getByText("2")).toBeInTheDocument()
    )
    expect(within(cards[0]).queryByRole("button")).toBeNull()
    expect(within(cards[1]).queryByRole("button")).toBeNull()
    expect(within(cards[3]).getByText("1")).toBeInTheDocument()
    expect(within(cards[4]).getByText("1")).toBeInTheDocument()
    fireEvent.click(
      within(cards[2]).getByRole("button", { name: "Create folder" })
    )
    expect(openCreateFolder).toHaveBeenCalledWith({ parentId: "root" })
    fireEvent.click(
      within(cards[3]).getByRole("button", { name: "Create VM" })
    )
    expect(openCreateVm).toHaveBeenCalledWith({ initialFolderId: "" })
    fireEvent.click(
      within(cards[4]).getByRole("button", { name: "Create VNet" })
    )
    expect(
      screen.getByRole("dialog", { name: "Create VNets" })
    ).toBeInTheDocument()
    expect(
      within(cards[5]).getByRole("link", { name: "Create pod" })
    ).toHaveAttribute("href", "/pods/create")
  })

  it("mounts the cluster section while principals are still loading", async () => {
    mockUsersQueryFn.mockReturnValue(new Promise(() => {}))

    renderWithQueryClient(<AdminDashboardPage />)

    expect(await screen.findByText("Cluster")).toBeInTheDocument()
  })

  it("shows current usage while chart history is still loading", async () => {
    const storageDeferred = createDeferred<Array<ApiStorage>>()
    const historyDeferred = createDeferred<ApiClusterUsageHistoryResponse>()
    mockStoragesQueryFn.mockReturnValue(storageDeferred.promise)
    mockClusterHistoryQueryFn.mockReturnValue(historyDeferred.promise)

    renderWithQueryClient(<AdminDashboardPage />)

    expect(screen.queryByLabelText("Loading cluster")).not.toBeInTheDocument()
    expect(screen.queryByTestId("usage-cpu")).not.toBeInTheDocument()

    storageDeferred.resolve([
      {
        storage: "local-lvm",
        type: "lvmthin",
        content: "images",
        avail: 768,
        total: 1024,
        used: 256,
        shared: 0,
        kamino_shared: false,
        kamino_excluded: false,
      },
    ])

    expect(await screen.findByTestId("usage-cpu")).toHaveTextContent("0.8 / 8")
    expect(screen.getByTestId("usage-cpu")).toHaveAttribute(
      "data-loading",
      "true"
    )
    expect(screen.getByTestId("usage-memory")).toHaveTextContent("1 / 16")
    expect(screen.getByTestId("usage-memory")).toHaveAttribute(
      "data-loading",
      "true"
    )
    expect(screen.getByTestId("usage-storage")).toHaveTextContent("256 / 1024")
    expect(screen.getByTestId("usage-storage")).toHaveAttribute(
      "data-loading",
      "true"
    )

    historyDeferred.resolve({ points: [], nodes: [], shared_storages: [] })

    await waitFor(() => {
      expect(screen.getByTestId("usage-cpu")).toHaveAttribute(
        "data-loading",
        "false"
      )
    })
    expect(screen.getByTestId("usage-memory")).toHaveAttribute(
      "data-loading",
      "false"
    )
    expect(screen.getByTestId("usage-storage")).toHaveAttribute(
      "data-loading",
      "false"
    )
  })
})
