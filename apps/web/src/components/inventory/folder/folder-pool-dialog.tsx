import {
  AppDialog,
  AppDialogPrimaryButton,
} from "@/components/dialogs/app-dialog"
import { Field, FieldLabel } from "@workspace/ui/components/field"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@workspace/ui/components/select"
import { Button } from "@workspace/ui/components/button"
import { DialogFooter } from "@workspace/ui/components/dialog"
import { InlineErrorAlert } from "@/components/feedback/inline-error-alert"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { useFolderPoolBinding } from "@/hooks/inventory/use-folder-pool-binding"
import { useState } from "react"

export function FolderPoolDialog({ id }: { id: string }) {
  const [open, setOpen] = useState(false)
  const [selection, setSelection] = useState<string | null>(null)
  const { binding, save } = useFolderPoolBinding(id, open, () => setOpen(false))
  const data = binding.data
  const value = selection ?? data?.pool_id ?? ":inherit"
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          setSelection(null)
          save.reset()
          setOpen(true)
        }}
      >
        Pool binding
      </Button>
      <AppDialog
        open={open}
        onOpenChange={setOpen}
        title="Proxmox pool binding"
        description="New guests use this pool. Existing guests keep their current pool membership."
      >
        {binding.isLoading ? (
          <Skeleton className="h-12 w-full" />
        ) : binding.error ? (
          <InlineErrorAlert
            error={binding.error}
            fallback="Failed to load pool binding."
          />
        ) : (
          data && (
            <>
              <Field>
                <FieldLabel htmlFor="folder-pool">
                  Pool for new guests
                </FieldLabel>
                <Select value={value} onValueChange={setSelection}>
                  <SelectTrigger id="folder-pool">
                    <SelectValue>
                      {value === ":inherit"
                        ? "Inherit from parent"
                        : value === ":create"
                          ? `Create ${data.suggested_pool_id}`
                          : value}
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value=":inherit">
                        Inherit from parent
                      </SelectItem>
                      {data.pool_id && !data.pools.includes(data.pool_id) && (
                        <SelectItem value={data.pool_id} disabled>
                          {data.pool_id} (missing)
                        </SelectItem>
                      )}
                      {data.pools.map((pool) => (
                        <SelectItem key={pool} value={pool}>
                          {pool}
                        </SelectItem>
                      ))}
                      {data.suggested_pool_id &&
                        !data.pools.includes(data.suggested_pool_id) && (
                          <SelectItem value=":create">
                            Create {data.suggested_pool_id}
                          </SelectItem>
                        )}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                <span className="text-sm text-muted-foreground">
                  Current placement: {data.effective_pool_id || "No pool"}
                </span>
                {value === ":create" && (
                  <span className="text-sm text-muted-foreground">
                    Deleting this folder also deletes the pool it creates.
                  </span>
                )}
              </Field>
              {save.error && (
                <InlineErrorAlert
                  error={save.error}
                  fallback="Failed to save pool binding."
                />
              )}
              <DialogFooter>
                <AppDialogPrimaryButton
                  pending={save.isPending}
                  pendingLabel="Saving"
                  disabled={value === (data.pool_id ?? ":inherit")}
                  onClick={() =>
                    save.mutate({
                      pool: value === ":inherit" ? "" : value,
                      create: value === ":create",
                    })
                  }
                >
                  Save binding
                </AppDialogPrimaryButton>
              </DialogFooter>
            </>
          )
        )}
      </AppDialog>
    </>
  )
}
