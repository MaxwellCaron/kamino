import type {
  AdminStats,
  DashboardStorageSummary,
} from "@/lib/admin/admin-dashboard"
import { UserGroupIcon, UserIcon } from "@hugeicons/core-free-icons"
import {
  buildStorageSummary,
  countInventoryStats,
  getDirectoryPreview,
} from "@/lib/admin/admin-dashboard"
import {
  groupsQueryOptions,
  usersQueryOptions,
} from "@/lib/principals/principals-api"
import {
  nodesQueryOptions,
  storagesQueryOptions,
} from "@/lib/vms/proxmox-options-api"
import { useQueries, useQuery } from "@tanstack/react-query"
import { getPrincipalColumns } from "@/components/admin/admin-principal-columns"
import { hasDirectInventoryCapability } from "@/lib/inventory/inventory-capabilities"
import { inventoryTreeQueryOptions } from "@/lib/inventory/inventory-api"
import { publishedPodsQueryOptions } from "@/lib/pods/publish-pod-api"
import { useMemo } from "react"
import { vnetsQueryOptions } from "@/lib/sdn/sdn-api"

const EMPTY_STORAGE_SUMMARY: DashboardStorageSummary = {
  localByNode: new Map(),
  shared: [],
  localTotal: { total: 0, used: 0 },
  sharedTotal: { total: 0, used: 0 },
  clusterTotal: { total: 0, used: 0 },
}

export function useAdminDashboardData() {
  const {
    data: users,
    error: usersError,
    isLoading: isUsersLoading,
  } = useQuery(usersQueryOptions)
  const {
    data: groups,
    error: groupsError,
    isLoading: isGroupsLoading,
  } = useQuery(groupsQueryOptions)
  const {
    data: inventoryTree,
    error: inventoryError,
    isLoading: isInventoryLoading,
  } = useQuery(inventoryTreeQueryOptions)
  const {
    data: nodesData,
    error: nodesError,
    isLoading: isNodesLoading,
  } = useQuery(nodesQueryOptions)

  const vnets = useQuery(vnetsQueryOptions)
  const publishedPods = useQuery(publishedPodsQueryOptions)

  const storageQueryOptions = useMemo(
    () => (nodesData ?? []).map((node) => storagesQueryOptions(node.node)),
    [nodesData]
  )
  const storageQueries = useQueries({ queries: storageQueryOptions })

  const userColumns = useMemo(
    () => getPrincipalColumns({ icon: UserIcon, label: "User" }),
    []
  )
  const groupColumns = useMemo(
    () => getPrincipalColumns({ icon: UserGroupIcon, label: "Group" }),
    []
  )

  const userPreview = useMemo(
    () => (usersError || !users ? [] : getDirectoryPreview(users)),
    [users, usersError]
  )
  const groupPreview = useMemo(
    () => (groupsError || !groups ? [] : getDirectoryPreview(groups)),
    [groups, groupsError]
  )

  const inventoryCounts = useMemo(
    () => inventoryTree && countInventoryStats(inventoryTree),
    [inventoryTree]
  )
  const stats: AdminStats = {
    users: users?.length,
    groups: groups?.length,
    folders: inventoryCounts?.folders,
    vms: inventoryCounts?.vms,
    vnets: vnets.data?.length,
    pods: publishedPods.data?.length,
  }
  const rootFolder = inventoryTree?.find((node) => node.kind === "folder")
  const folderParentId = hasDirectInventoryCapability(
    rootFolder?.permissions,
    "createFolder"
  )
    ? rootFolder?.id
    : undefined

  const storageSummary = useMemo(() => {
    if (nodesError || !nodesData) {
      return null
    }
    return buildStorageSummary(
      nodesData,
      storageQueries.map((query) => query.data)
    )
  }, [nodesData, nodesError, storageQueries])
  const storageError = useMemo(
    () => storageQueries.find((query) => query.error)?.error,
    [storageQueries]
  )
  const isClusterCapacityLoading =
    isNodesLoading ||
    (nodesData !== undefined &&
      nodesData.length > 0 &&
      storageQueries.some((query) => query.isLoading))

  const error =
    inventoryError ??
    usersError ??
    groupsError ??
    vnets.error ??
    publishedPods.error
  const isLoading =
    isUsersLoading ||
    isGroupsLoading ||
    isInventoryLoading ||
    vnets.isLoading ||
    publishedPods.isLoading ||
    isClusterCapacityLoading
  const isEmpty =
    !isLoading &&
    !error &&
    !nodesError &&
    Object.values(stats).every((value) => value === 0) &&
    nodesData?.length === 0

  return {
    cluster: {
      isCapacityLoading: isClusterCapacityLoading,
      nodes: nodesData ?? [],
      nodesError,
      storageError,
      storageSummary: storageSummary ?? EMPTY_STORAGE_SUMMARY,
    },
    header: { stats, folderParentId },
    principals: {
      groupColumns,
      groupPreview,
      groupsError,
      isGroupsLoading,
      userColumns,
      userPreview,
      usersError,
      isUsersLoading,
    },
    state: { error, isEmpty, isLoading },
  }
}
