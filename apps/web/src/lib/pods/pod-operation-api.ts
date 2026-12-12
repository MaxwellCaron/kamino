import { apiJson, apiVoid } from "@/lib/api/api-json"

export interface PodOperationReview {
  id: string
  kind: string
  scope: string
  target_pool: string
  folder_id: string | null
  vms: Array<{
    name: string
    action: string
    node: string
    vmid: number
    task_upid: string
    expected_uuid: string
    observation: string
  }>
}

export const podOperationReviewsQueryOptions = {
  queryKey: ["pods", "operation-reviews"] as const,
  queryFn: () =>
    apiJson<Array<PodOperationReview>>(
      "/api/v1/pods/operations/reviews",
      "load pod operations awaiting review"
    ),
}

export function resolvePodOperation(id: string) {
  return apiVoid(
    `/api/v1/pods/operations/reviews/${encodeURIComponent(id)}/resolve`,
    "complete pod operation review",
    { method: "POST" }
  )
}
