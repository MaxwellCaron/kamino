import { beforeEach, describe, expect, it, vi } from "vitest"
import type { AuthUser } from "@/lib/auth/auth-types"
import { DashboardHomePage } from "@/components/dashboard/dashboard-home-page"
import { renderWithQueryClient } from "@/test/test-utils"
import { screen } from "@testing-library/react"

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

vi.mock("@/hooks/inventory/use-inventory-favorites", () => ({
  useInventoryFavorites: () => ({
    favoriteIds: new Set<string>(),
    toggleFavorite: vi.fn(),
  }),
}))

vi.mock("@/components/app-shell/grainient-background", () => ({
  GrainientBackground: () => null,
}))

vi.mock("@/hooks/scroll/use-scroll-restore-on-ready", () => ({
  useScrollRestoreOnReady: () => {},
}))

vi.mock("@/components/dashboard/dashboard-question-activity-card", () => ({
  DashboardQuestionActivityCard: () => null,
}))

vi.mock("@/components/dashboard/dashboard-cloned-pod-card", () => ({
  DashboardCurrentClonedPodCard: () => null,
}))

vi.mock("@/components/dashboard/dashboard-published-pods-card", () => ({
  DashboardRecentPodsCard: () => null,
}))

vi.mock("@/components/dashboard/dashboard-favorites-card", () => ({
  DashboardFavoritesCard: () => null,
}))

vi.mock("@/components/dashboard/personal-pod-card", () => ({
  PersonalPodCard: () => null,
}))

const testUser: AuthUser = {
  id: "user-1",
  username: "tester",
  group_count: 0,
  management_permissions: { grants: [] },
}

function resolveDashboardDefaults() {
  mockInventoryTreeQueryFn.mockResolvedValue([])
  mockPersonalPodQueryFn.mockResolvedValue({ configured: false })
  mockPodCatalogQueryFn.mockResolvedValue([])
  mockQuestionActivityQueryFn.mockResolvedValue([])
  mockCloneSummariesQueryFn.mockResolvedValue([])
  mockVmStatusQueryFn.mockResolvedValue({})
}

describe("DashboardHomePage", () => {
  beforeEach(() => {
    mockInventoryTreeQueryFn.mockReset()
    mockPersonalPodQueryFn.mockReset()
    mockPodCatalogQueryFn.mockReset()
    mockQuestionActivityQueryFn.mockReset()
    mockCloneSummariesQueryFn.mockReset()
    mockVmStatusQueryFn.mockReset()
    resolveDashboardDefaults()
  })

  it("shows statistics error and em dash values when inventory fails", async () => {
    mockInventoryTreeQueryFn.mockRejectedValue(new Error("Inventory failed"))

    renderWithQueryClient(<DashboardHomePage user={testUser} />)

    expect(await screen.findByText(/Inventory failed/)).toBeInTheDocument()
    expect(screen.getAllByText("—").length).toBeGreaterThan(0)
    expect(screen.queryByText("0", { selector: "h3" })).not.toBeInTheDocument()
  })
})
