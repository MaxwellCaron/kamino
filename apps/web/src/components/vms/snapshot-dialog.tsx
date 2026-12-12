import {
  AppDialog,
  AppDialogPrimaryButton,
  AppDialogScrollBody,
} from "@/components/dialogs/app-dialog"
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@workspace/ui/components/field"
import {
  directSnapshotSchema,
  generateSnapshotName,
} from "@/lib/vms/snapshot-form"
import { Camera01Icon } from "@hugeicons/core-free-icons"
import { Checkbox } from "@workspace/ui/components/checkbox"
import { CountedTextareaField } from "@/components/forms/counted-textarea-field"
import { DialogFooter } from "@workspace/ui/components/dialog"
import { Input } from "@workspace/ui/components/input"
import { formatVmReference } from "@/lib/vms/vm-reference"
import { getCreateSnapshotToastOptions } from "@/lib/vms/vm-toasts"
import { showSingleMutationToast } from "@/components/feedback/mutation-progress-toast"
import { useCreateSnapshot } from "@/hooks/vms/use-vm-actions"
import { useDialogSessionKey } from "@/hooks/dialogs/use-dialog-session-key"
import { useForm } from "@tanstack/react-form"

type SnapshotDialogProps = {
  itemId: string
  vmid?: number
  vmName?: string
  guestType?: "qemu" | "lxc"
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function SnapshotDialog({
  itemId,
  vmid,
  vmName,
  guestType,
  open,
  onOpenChange,
}: SnapshotDialogProps) {
  const sessionKey = useDialogSessionKey({ open })

  return (
    <AppDialog
      open={open}
      onOpenChange={onOpenChange}
      icon={Camera01Icon}
      title="Snapshot"
      description={`Take a point-in-time snapshot for ${formatVmReference(
        vmid,
        vmName
      )}.`}
    >
      <SnapshotForm
        key={sessionKey}
        itemId={itemId}
        guestType={guestType}
        onOpenChange={onOpenChange}
      />
    </AppDialog>
  )
}

function SnapshotForm({
  itemId,
  guestType,
  onOpenChange,
}: Pick<SnapshotDialogProps, "itemId" | "guestType" | "onOpenChange">) {
  const create = useCreateSnapshot(itemId)
  const isLxc = guestType === "lxc"

  const form = useForm({
    defaultValues: {
      snapname: generateSnapshotName(),
      description: "",
      vmstate: false,
    },
    validators: {
      onSubmit: directSnapshotSchema,
    },
    onSubmit: ({ value }) => {
      const parsed = directSnapshotSchema.parse(value)
      onOpenChange(false)

      showSingleMutationToast(
        getCreateSnapshotToastOptions(
          create.mutateAsync({
            itemId,
            snapname: parsed.snapname,
            description: parsed.description || undefined,
            vmstate: isLxc ? false : parsed.vmstate,
          }),
          parsed.snapname
        )
      )
    },
  })

  return (
    <form
      action={() => {
        void form.handleSubmit()
      }}
    >
      <AppDialogScrollBody>
        <FieldGroup>
          <form.Field name="snapname">
            {(field) => {
              const isInvalid =
                field.state.meta.isTouched && !field.state.meta.isValid

              return (
                <Field data-invalid={isInvalid}>
                  <FieldLabel htmlFor="snapname">Name</FieldLabel>
                  <Input
                    id="snapname"
                    placeholder="my-snapshot"
                    aria-invalid={isInvalid}
                    aria-errormessage={
                      isInvalid ? "snapshot-name-error" : undefined
                    }
                    value={field.state.value}
                    onChange={(event) => field.handleChange(event.target.value)}
                    onBlur={field.handleBlur}
                  />
                  {isInvalid && (
                    <FieldError
                      id="snapshot-name-error"
                      errors={field.state.meta.errors}
                    />
                  )}
                </Field>
              )
            }}
          </form.Field>
          <form.Field name="description">
            {(field) => {
              const isInvalid =
                field.state.meta.isTouched && !field.state.meta.isValid

              return (
                <CountedTextareaField
                  id="description"
                  label="Description"
                  placeholder="Optional description..."
                  isInvalid={isInvalid}
                  value={field.state.value}
                  onValueChange={field.handleChange}
                  onBlur={field.handleBlur}
                  maxLength={256}
                  className="max-h-100"
                  errors={isInvalid ? field.state.meta.errors : []}
                />
              )
            }}
          </form.Field>
          {!isLxc && (
            <form.Field name="vmstate">
              {(field) => (
                <Field orientation="horizontal">
                  <Checkbox
                    id="vmstate"
                    checked={field.state.value}
                    onCheckedChange={(checked) => field.handleChange(!!checked)}
                  />
                  <FieldContent>
                    <FieldLabel htmlFor="vmstate">Include VM state</FieldLabel>
                    <FieldDescription>
                      Save the RAM contents along with the snapshot. Uses more
                      storage.
                    </FieldDescription>
                  </FieldContent>
                </Field>
              )}
            </form.Field>
          )}
        </FieldGroup>
      </AppDialogScrollBody>
      <DialogFooter>
        <form.Subscribe selector={(state) => state.isSubmitting}>
          {(isSubmitting) => (
            <AppDialogPrimaryButton pending={isSubmitting}>
              Create
            </AppDialogPrimaryButton>
          )}
        </form.Subscribe>
      </DialogFooter>
    </form>
  )
}
