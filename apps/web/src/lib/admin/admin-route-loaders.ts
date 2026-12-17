import {
  groupsQueryOptions,
  usersQueryOptions,
} from "@/lib/principals/principals-api"
import {
  nodesQueryOptions,
  storagesQueryOptions,
} from "@/lib/vms/proxmox-options-api"
import type { QueryClient } from "@tanstack/react-query"
import { inventoryTreeQueryOptions } from "@/lib/inventory/inventory-api"
import { publishedPodsQueryOptions } from "@/lib/pods/publish-pod-api"
import { vnetsQueryOptions } from "@/lib/sdn/sdn-api"

async function preloadClusterCapacity(queryClient: QueryClient) {
  const nodes = await queryClient.ensureQueryData(nodesQueryOptions)

  await Promise.allSettled(
    nodes.map((node) =>
      queryClient.ensureQueryData(storagesQueryOptions(node.node))
    )
  )
}

export async function preloadAdminDashboard(queryClient: QueryClient) {
  await Promise.allSettled([
    queryClient.ensureQueryData(usersQueryOptions),
    queryClient.ensureQueryData(groupsQueryOptions),
    queryClient.ensureQueryData(inventoryTreeQueryOptions),
    queryClient.ensureQueryData(vnetsQueryOptions),
    queryClient.ensureQueryData(publishedPodsQueryOptions),
    preloadClusterCapacity(queryClient),
  ])
}
