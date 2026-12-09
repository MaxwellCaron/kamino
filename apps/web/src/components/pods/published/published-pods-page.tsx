import type {
  PendingCloneBulkAction,
  PublishedPodsStats,
} from "@/lib/pods/published-pods-types"
import { getRouteApi, useNavigate } from "@tanstack/react-router"
import { useMemo, useState } from "react"
import type { ConfirmConfig } from "@/lib/confirm-dialog"
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog"
import { Delete01Icon } from "@hugeicons/core-free-icons"
import { ManagerCloneDialog } from "@/components/pods/published/manager-clone-dialog"
import { ManualRouterCloneDialog } from "@/components/pods/published/manual-router-clone-dialog"
import { PodOperationReviews } from "@/components/pods/published/pod-operation-reviews"
import type { PublishedPodCatalogEntry } from "@/lib/pods/pod-types"
import { PublishedPodsCatalogCard } from "@/components/pods/published/published-pods-catalog-card"
import { PublishedPodsHeaderCard } from "@/components/pods/published/published-pods-header-card"
import { canAccessAdmin } from "@/lib/auth/management-permissions"
import { getPublishedPodsColumns } from "@/components/pods/published/published-pods-columns"
import { podCloneTargetsQueryOptions } from "@/lib/pods/clone-targets-api"
import { publishedPodsQueryOptions } from "@/lib/pods/publish-pod-api"
import { showSingleMutationToast } from "@/components/feedback/mutation-progress-toast"
import { usePublishedPodsBulkConfirm } from "@/hooks/pods/published/use-published-pods-bulk-confirm"
import { usePublishedPodsManagerClones } from "@/hooks/pods/published/use-published-pods-manager-clones"
import { usePublishedPodsPageMutations } from "@/hooks/pods/published/use-published-pods-page-mutations"
import { useQuery } from "@tanstack/react-query"

function computePublishedPodsStats(
  publishedPods: Array<PublishedPodCatalogEntry>
): PublishedPodsStats {
  const listed = publishedPods.filter((pod) => pod.status === "listed").length
  const restricted = publishedPods.filter(
    (pod) => pod.audience.length > 0
  ).length
  const totalClones = publishedPods.reduce(
    (sum, pod) => sum + pod.clone_count,
    0
  )

  return {
    total: publishedPods.length,
    listed,
    unlisted: publishedPods.length - listed,
    restricted,
    totalClones,
  }
}

const publishedRouteApi = getRouteApi("/_pods/pods/published")

export function PublishedPodsPage() {
  const { user } = publishedRouteApi.useRouteContext()
  const navigate = useNavigate()
  const {
    data: podsData,
    error: podsError,
    isLoading: isPodsLoading,
  } = useQuery(publishedPodsQueryOptions)
  const { data: cloneTargetsData } = useQuery(podCloneTargetsQueryOptions)
  const pods = podsData ?? []
  const [pendingDeletePod, setPendingDeletePod] =
    useState<PublishedPodCatalogEntry | null>(null)
  const [pendingCloneBulkAction, setPendingCloneBulkAction] =
    useState<PendingCloneBulkAction>(null)
  const [manualRouterCloneOpen, setManualRouterCloneOpen] = useState(false)

  const {
    pendingPrincipalIdsByPodId,
    pendingManagerClonePod,
    setPendingManagerClonePod,
    handleManagerClone,
  } = usePublishedPodsManagerClones()

  const {
    statusMutation,
    showStatusToast,
    deleteMutation,
    deleteCloneMutation,
  } = usePublishedPodsPageMutations({
    onDeleteSettled: () => setPendingDeletePod(null),
  })

  const stats = useMemo(
    () => computePublishedPodsStats(podsData ?? []),
    [podsData]
  )
  const cloneTargetLabels = useMemo(
    () =>
      new Map(
        (cloneTargetsData ?? []).map((target) => [target.key, target.label])
      ),
    [cloneTargetsData]
  )

  const columns = useMemo(
    () =>
      getPublishedPodsColumns({
        cloneTargetLabels,
        onDelete: setPendingDeletePod,
        onEdit: (pod) => {
          navigate({
            to: "/pods/publish",
            search: { podId: pod.id },
          })
        },
        onStatusChange: (pod, status) => {
          showStatusToast(pod, status)
        },
        onCloneBulkAction: (pod, action) => {
          setPendingCloneBulkAction({ pod, action })
        },
        cloneBulkActionPending: deleteCloneMutation.isPending,
        statusChangePendingId: statusMutation.isPending
          ? statusMutation.variables.id
          : null,
        onManagerClone: setPendingManagerClonePod,
      }),
    [
      navigate,
      cloneTargetLabels,
      statusMutation,
      showStatusToast,
      deleteCloneMutation.isPending,
      setPendingManagerClonePod,
    ]
  )

  const deleteConfirm: ConfirmConfig | null = pendingDeletePod
    ? {
        title: "Delete Published Pod?",
        description: `This permanently deletes "${pendingDeletePod.title}", its source Pod Folder, the nested Virtual Machines and Templates folders, and every source VM and template in Proxmox. All cloned pods must be deleted first.`,
        actionLabel: "Delete Pod",
        icon: Delete01Icon,
        variant: "destructive",
        onConfirm: () => {
          showSingleMutationToast({
            title: "Deleting",
            name: pendingDeletePod.title,
            promise: () => deleteMutation.mutateAsync(pendingDeletePod.id),
            successDescription: "Deleted",
          })
        },
      }
    : null

  const bulkConfirm = usePublishedPodsBulkConfirm({
    pendingCloneBulkAction,
    deleteCloneMutation,
  })

  return (
    <div className="@container/main relative flex flex-1 flex-col gap-2">
      {!isPodsLoading && (
        <>
          <div className="flex flex-col gap-4 px-4 py-4 md:gap-6 md:py-6 lg:px-6">
            <PublishedPodsHeaderCard
              stats={stats}
              onCloneRouter={() => setManualRouterCloneOpen(true)}
            />
            {canAccessAdmin(user.management_permissions) && (
              <PodOperationReviews />
            )}
            <PublishedPodsCatalogCard
              columns={columns}
              error={podsError}
              isLoading={isPodsLoading}
              pods={pods}
            />
          </div>

          {deleteConfirm && (
            <ConfirmDialog
              config={deleteConfirm}
              onClose={() => setPendingDeletePod(null)}
            />
          )}
          {bulkConfirm && (
            <ConfirmDialog
              config={bulkConfirm}
              onClose={() => setPendingCloneBulkAction(null)}
            />
          )}
          <ManagerCloneDialog
            pod={pendingManagerClonePod}
            open={pendingManagerClonePod !== null}
            onOpenChange={(open) => {
              if (!open) setPendingManagerClonePod(null)
            }}
            pendingPrincipalIdsByPodId={pendingPrincipalIdsByPodId}
            onConfirm={(pod, principals) => handleManagerClone(pod, principals)}
          />
          <ManualRouterCloneDialog
            open={manualRouterCloneOpen}
            onOpenChange={setManualRouterCloneOpen}
          />
        </>
      )}
    </div>
  )
}
