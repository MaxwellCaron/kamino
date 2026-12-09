import type {
  ApiInventoryItem,
  ApiTreeNode,
} from "@/lib/inventory/inventory-types"
import { getRouteApi, notFound } from "@tanstack/react-router"
import {
  inventoryItemQueryOptions,
  inventoryTreeQueryOptions,
} from "@/lib/inventory/inventory-api"
import { vmOverviewQueryOptions, vmStatusQueryOptions } from "@/lib/vms/vm-api"
import { SnapshotsTable } from "@/components/vms/dashboard/snapshot-table"
import { VmHeader } from "@/components/vms/dashboard/vm-header"
import { VmNotes } from "@/components/vms/dashboard/vm-notes"
import { VmPowerControls } from "@/components/vms/dashboard/vm-power-controls"
import { findInventoryTreeNode as findTreeNode } from "@/lib/inventory/inventory-tree"
import { getVmCapabilities } from "@/lib/inventory/inventory-capabilities"
import { isApiErrorStatus } from "@/lib/api/api-error"
import { useIsVncSessionPinned } from "@/hooks/vms/console/use-vnc-session-visibility"
import { useQuery } from "@tanstack/react-query"
import { useVmDashboardResources } from "@/hooks/vms/use-vm-dashboard-resources"

const vmDashboardRouteApi = getRouteApi("/_dashboard/inventory/items/$itemId")

function findDashboardTreeNode(
  tree: Array<ApiTreeNode> | undefined,
  itemId: string
) {
  return tree ? findTreeNode(tree, itemId) : null
}

function resolveDashboardNode(
  treeNode: ApiTreeNode | null,
  item: ApiInventoryItem | undefined
): ApiTreeNode | null {
  if (treeNode) return treeNode
  if (!item) return null

  return {
    id: item.id,
    name: item.name,
    kind: item.kind,
    permissions: item.permissions,
    vm: item.vm,
  }
}

function getVmDashboardState(
  node: ApiTreeNode | null,
  vmStatuses: Record<number, string> | undefined
) {
  const vm = node?.vm ?? null
  const isTemplate = vm?.is_template ?? false
  const powerStatus = vm ? vmStatuses?.[vm.vmid] : undefined
  const available =
    !!vm && (!vm.observation_status || vm.observation_status === "present")
  const isVmRunning = powerStatus === "running"

  return {
    isTemplate,
    powerStatus,
    shouldFetchOverview: available,
    shouldFetchResources: available && !isTemplate && isVmRunning,
    vm,
  }
}

function validateDashboardNode({
  isItemError,
  isLoading,
  itemError,
  node,
  vm,
}: {
  isItemError: boolean
  isLoading: boolean
  itemError: unknown
  node: ApiTreeNode | null
  vm: ApiTreeNode["vm"] | null
}) {
  if (isLoading) return
  if (!node && isItemError) {
    if (isApiErrorStatus(itemError, 404)) throw notFound()
    throw itemError
  }
  if (!node || !vm) throw notFound()
}

function VmDashboardContent({
  capabilities,
  itemId,
  node,
  overviewState,
  powerStatus,
  resources,
  vm,
}: {
  capabilities: ReturnType<typeof getVmCapabilities>
  itemId: string
  node: ApiTreeNode
  overviewState: {
    error: boolean
    networks: React.ComponentProps<typeof VmHeader>["networks"]
    pending: boolean
  }
  powerStatus: string | undefined
  resources: React.ComponentProps<typeof VmHeader>["resources"]
  vm: NonNullable<ApiTreeNode["vm"]>
}) {
  const isTemplate = vm.is_template

  return (
    <div className="flex flex-col gap-4 px-4 py-4 md:gap-6 md:py-6 lg:px-6">
      <VmHeader
        node={node}
        itemId={itemId}
        vm={vm}
        powerStatus={powerStatus}
        resources={resources}
        networks={overviewState.networks}
        addresses={vm.addresses}
        isNetworksLoading={overviewState.pending}
        isNetworksError={overviewState.error}
        isTemplate={isTemplate}
      />
      <div className="grid grid-cols-1 gap-4 md:gap-6 lg:grid-cols-3">
        <VmPowerControls
          node={node}
          itemId={itemId}
          vm={vm}
          powerStatus={powerStatus}
          isTemplate={isTemplate}
        />
        <div className={isTemplate ? "lg:col-span-3" : "lg:col-span-2"}>
          <VmNotes node={node} itemId={itemId} vm={vm} />
        </div>
      </div>
      {capabilities.viewSnapshots.enabled ? (
        <SnapshotsTable
          itemId={itemId}
          vmid={vm.vmid}
          vmName={node.name}
          guestType={vm.guest_type}
          isTemplate={isTemplate}
          permissions={{
            canView: capabilities.viewSnapshots.enabled,
            canManage: capabilities.snapshot.mode === "direct",
            canRequest: capabilities.snapshot.mode === "request",
          }}
        />
      ) : null}
    </div>
  )
}

export function VmDashboardPage() {
  const { itemId } = vmDashboardRouteApi.useParams()
  const { data: tree, isLoading: isTreeLoading } = useQuery(
    inventoryTreeQueryOptions
  )
  const { data: vmStatuses } = useQuery(vmStatusQueryOptions)
  const treeNode = findDashboardTreeNode(tree, itemId)
  const {
    data: item,
    error: itemError,
    isError: isItemError,
    isLoading: isItemLoading,
  } = useQuery({
    ...inventoryItemQueryOptions(itemId),
    enabled: !treeNode,
  })
  const node = resolveDashboardNode(treeNode, item)
  const isLoading = isTreeLoading || (!treeNode && isItemLoading)
  const {
    isTemplate,
    powerStatus,
    shouldFetchOverview,
    shouldFetchResources,
    vm,
  } = getVmDashboardState(node, vmStatuses)
  const isConsolePinned = useIsVncSessionPinned(itemId)
  const {
    data: overview,
    isError: isOverviewError,
    isPending: isOverviewPending,
  } = useQuery({
    ...vmOverviewQueryOptions(itemId),
    enabled: shouldFetchOverview,
  })
  const { data: resources } = useVmDashboardResources({
    itemId,
    enabled: shouldFetchResources && !isConsolePinned,
    overviewSettled: shouldFetchOverview && !isOverviewPending,
    initialResources: overview?.resources,
  })
  const capabilities = getVmCapabilities(node?.permissions, {
    isTemplate,
    guestType: vm?.guest_type,
  })
  validateDashboardNode({
    isItemError,
    isLoading,
    itemError,
    node,
    vm,
  })

  if (
    vm &&
    node &&
    (vm.observation_status === "missing" ||
      vm.observation_status === "conflict")
  ) {
    return (
      <section className="space-y-2 px-4 py-6 lg:px-6">
        <h1 className="text-2xl font-semibold">{node.name}</h1>
        <p role="status">
          {vm.observation_status === "missing"
            ? "This guest is missing from Proxmox."
            : "This guest’s identity conflicts with the inventory record."}
        </p>
        <p className="text-sm text-muted-foreground">
          VM {vm.vmid} on {vm.node}
          {vm.last_seen_at && (
            <>
              {" "}
              · Last seen{" "}
              {new Date(vm.last_seen_at)
                .toISOString()
                .replace("T", " ")
                .slice(0, 19) + " UTC"}
            </>
          )}
        </p>
      </section>
    )
  }

  return (
    <div className="@container/main relative flex flex-1 flex-col gap-2">
      {node && vm ? (
        <VmDashboardContent
          capabilities={capabilities}
          itemId={itemId}
          node={node}
          overviewState={{
            error: isOverviewError,
            networks: overview?.networks,
            pending: isOverviewPending,
          }}
          powerStatus={powerStatus}
          resources={shouldFetchResources ? resources : undefined}
          vm={vm}
        />
      ) : null}
    </div>
  )
}
