import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@workspace/ui/components/card"
import { AppActionButton } from "@/components/app-action-button"
import { InlineErrorAlert } from "@/components/feedback/inline-error-alert"
import { usePodOperationReviews } from "@/hooks/pods/use-pod-operation-reviews"

export function PodOperationReviews() {
  const { reviews, resolve } = usePodOperationReviews()
  if (reviews.isError) {
    return (
      <InlineErrorAlert
        error={reviews.error}
        fallback="Could not load pod operations awaiting review"
      />
    )
  }
  if (!reviews.data?.length) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>Pod operations awaiting review</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {reviews.data.map((op) => (
          <details key={op.id} className="min-w-0">
            <summary className="cursor-pointer font-medium">
              {op.kind} · {op.id}
            </summary>
            <div className="mt-2 flex flex-col items-start gap-2 text-sm">
              <span className="break-all">Scope {op.scope}</span>
              {op.target_pool && (
                <span className="break-all">Proxmox pool {op.target_pool}</span>
              )}
              {op.folder_id && (
                <span className="break-all">Folder {op.folder_id}</span>
              )}
              {op.vms.map((vm) => (
                <div key={vm.vmid} className="flex flex-col gap-1">
                  <span>
                    {vm.action} · {vm.name} · {vm.node}/{vm.vmid}
                  </span>
                  <span>{vm.observation}</span>
                  <span className="break-all text-muted-foreground">
                    Expected UUID {vm.expected_uuid}
                  </span>
                  {vm.task_upid && (
                    <code className="break-all">{vm.task_upid}</code>
                  )}
                </div>
              ))}
              <p>
                Check the resources in Proxmox and Kamino. Completing this
                review releases the operation for retry.
              </p>
              <AppActionButton
                variant="outline"
                size="sm"
                pending={resolve.isPending && resolve.variables === op.id}
                disabled={resolve.isPending}
                onClick={() => resolve.mutate(op.id)}
              >
                Complete review
              </AppActionButton>
            </div>
          </details>
        ))}
        {resolve.isError && (
          <InlineErrorAlert
            error={resolve.error}
            fallback="Could not complete review"
          />
        )}
      </CardContent>
    </Card>
  )
}
