import {
  podOperationReviewsQueryOptions,
  resolvePodOperation,
} from "@/lib/pods/pod-operation-api"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

export function usePodOperationReviews() {
  const client = useQueryClient()
  const reviews = useQuery(podOperationReviewsQueryOptions)
  const resolve = useMutation({
    mutationFn: resolvePodOperation,
    onSuccess: () =>
      client.invalidateQueries({
        queryKey: podOperationReviewsQueryOptions.queryKey,
      }),
  })
  return { reviews, resolve }
}
