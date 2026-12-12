import { beforeEach, describe, expect, it, vi } from "vitest"
import { createTestQueryClient } from "@/test/test-utils"
import { inventoryTreeQueryOptions } from "@/lib/inventory/inventory-api"
import { preloadUserDashboard } from "./dashboard-route-loaders"
import { vmStatusQueryOptions } from "@/lib/vms/vm-api"

const {
  mockInventoryTreeQueryFn,
  mockPersonalPodQueryFn,
  mockPodCatalogQueryFn,
  mockQuestionActivityQueryFn,
  mockCloneSummariesQueryFn,
  mockVmStatusQueryFn,
} = vi.hoisted(() => ({
  mockInventoryTreeQueryFn: vi.fn(),
  mockPersonalPodQueryFn: vi.fn(),
  mockPodCatalogQueryFn: vi.fn(),
  mockQuestionActivityQueryFn: vi.fn(),
  mockCloneSummariesQueryFn: vi.fn(),
  mockVmStatusQueryFn: vi.fn(),
}))

vi.mock("@/lib/inventory/inventory-api", () => ({
  inventoryTreeQueryOptions: {
    queryKey: ["inventory", "tree"],
    queryFn: mockInventoryTreeQueryFn,
  },
}))

vi.mock("@/lib/pods/personal-pod-api", () => ({
  personalPodQueryOptions: {
    queryKey: ["pods", "personal"],
    queryFn: mockPersonalPodQueryFn,
  },
}))

vi.mock("@/lib/pods/publish-pod-api", () => ({
  podCatalogQueryOptions: {
    queryKey: ["pods", "catalog"],
    queryFn: mockPodCatalogQueryFn,
  },
}))

vi.mock("@/lib/pods/clone-pod-api", () => ({
  podQuestionActivityQueryOptions: () => ({
    queryKey: ["pods", "question-activity"],
    queryFn: mockQuestionActivityQueryFn,
  }),
  catalogCloneSummariesQueryOptions: () => ({
    queryKey: ["pods", "catalog", "clones", "summary"],
    queryFn: mockCloneSummariesQueryFn,
  }),
}))

vi.mock("@/lib/vms/vm-api", () => ({
  vmStatusQueryOptions: {
    queryKey: ["vms", "status"],
    queryFn: mockVmStatusQueryFn,
  },
}))

function resetMocks() {
  mockInventoryTreeQueryFn.mockReset()
  mockPersonalPodQueryFn.mockReset()
  mockPodCatalogQueryFn.mockReset()
  mockQuestionActivityQueryFn.mockReset()
  mockCloneSummariesQueryFn.mockReset()
  mockVmStatusQueryFn.mockReset()
}

function resolveUserDashboardDefaults() {
  mockInventoryTreeQueryFn.mockResolvedValue([])
  mockPersonalPodQueryFn.mockResolvedValue({ configured: false })
  mockPodCatalogQueryFn.mockResolvedValue([])
  mockQuestionActivityQueryFn.mockResolvedValue([])
  mockCloneSummariesQueryFn.mockResolvedValue([])
  mockVmStatusQueryFn.mockResolvedValue({})
}

describe("preloadUserDashboard", () => {
  let queryClient: ReturnType<typeof createTestQueryClient>

  beforeEach(() => {
    resetMocks()
    resolveUserDashboardDefaults()
    queryClient = createTestQueryClient()
  })

  it("starts independent queries before any one resolves", async () => {
    const started: Array<string> = []
    let releaseInventory!: () => void

    mockInventoryTreeQueryFn.mockImplementation(
      () =>
        new Promise((resolve) => {
          started.push("inventory")
          releaseInventory = () => resolve([])
        })
    )
    mockVmStatusQueryFn.mockImplementation(() => {
      started.push("vm-status")
      return Promise.resolve({})
    })

    const preloadPromise = preloadUserDashboard(queryClient)
    await Promise.resolve()
    expect(started).toContain("inventory")
    expect(started).toContain("vm-status")
    releaseInventory()
    await preloadPromise
  })

  it("keeps successful cache entries when another query rejects", async () => {
    mockInventoryTreeQueryFn.mockRejectedValue(new Error("inventory failed"))
    mockVmStatusQueryFn.mockResolvedValue({ 101: "running" })

    await preloadUserDashboard(queryClient)

    expect(queryClient.getQueryData(vmStatusQueryOptions.queryKey)).toEqual({
      101: "running",
    })
    expect(
      queryClient.getQueryState(inventoryTreeQueryOptions.queryKey)?.status
    ).toBe("error")
  })
})
