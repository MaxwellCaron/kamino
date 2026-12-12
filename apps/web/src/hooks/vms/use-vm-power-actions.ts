import {
  PlayIcon,
  PowerIcon,
  Refresh03Icon,
  StopIcon,
} from "@hugeicons/core-free-icons"
import type { ApiBulkVmMutationResponse } from "@/lib/vms/vm-types"
import type { ApiTreeNodePermissions } from "@/lib/inventory/inventory-types"
import type { ConfirmConfig } from "@/lib/confirm-dialog"
import type { IconSvgElement } from "@hugeicons/react"
import { formatVmReference } from "@/lib/vms/vm-reference"
import { hasDirectInventoryCapability } from "@/lib/inventory/inventory-capabilities"
import { showSingleMutationToast } from "@/components/feedback/mutation-progress-toast"
import { useCallback } from "react"
import { useVmPowerAction } from "@/hooks/vms/use-vm-actions"

export type VmPowerAction = "start" | "shutdown" | "reboot" | "stop"

type PowerIcon = IconSvgElement

type VmPowerActionDefinition = {
  action: VmPowerAction
  label: string
  icon: PowerIcon
  dialogVariant: NonNullable<ConfirmConfig["variant"]>
  description: (vmIdentifier: string) => string
  loading: string
  success: string
}

export type VmPowerActionItem = VmPowerActionDefinition & {
  disabled: boolean
  disabledReason?: string
}

type UseVmPowerActionsOptions = {
  itemId: string
  permissions?: ApiTreeNodePermissions
  powerStatus?: string
  vmid?: number | null
  vmName?: string | null
  disabled?: boolean
}

const VM_POWER_ACTION_DEFINITIONS: Array<VmPowerActionDefinition> = [
  {
    action: "start",
    label: "Start",
    icon: PlayIcon,
    dialogVariant: "default",
    description: (vmIdentifier) => `This will power on ${vmIdentifier}.`,
    loading: "Starting",
    success: "started",
  },
  {
    action: "shutdown",
    label: "Shutdown",
    icon: PowerIcon,
    dialogVariant: "destructive",
    description: (vmIdentifier) =>
      `This will send a shutdown signal to ${vmIdentifier}.`,
    loading: "Shutting down",
    success: "shut down",
  },
  {
    action: "reboot",
    label: "Reboot",
    icon: Refresh03Icon,
    dialogVariant: "destructive",
    description: (vmIdentifier) =>
      `This will send a reboot signal to ${vmIdentifier}.`,
    loading: "Rebooting",
    success: "rebooted",
  },
  {
    action: "stop",
    label: "Stop",
    icon: StopIcon,
    dialogVariant: "destructive",
    description: (vmIdentifier) =>
      `This will immediately stop ${vmIdentifier}.`,
    loading: "Stopping",
    success: "stopped",
  },
]

function getVmPowerActionDefinition(action: VmPowerAction) {
  return VM_POWER_ACTION_DEFINITIONS.find((item) => item.action === action)!
}

function getVmPowerActionDisabledReason(
  action: VmPowerAction,
  powerStatus?: string
) {
  if (action === "start") {
    return powerStatus === "running" ? "VM is already running." : undefined
  }

  return powerStatus === "running" ? undefined : "VM is not running."
}

function assertSingleItemMutationSucceeded(
  result: ApiBulkVmMutationResponse,
  fallback: string
) {
  if (result.failed.length > 0 || result.succeeded.length === 0) {
    throw new Error(result.failed[0]?.error ?? fallback)
  }

  return result
}

function getVmPowerActionConfig(
  action: VmPowerAction,
  vmid?: number | null,
  vmName?: string | null
): Omit<ConfirmConfig, "onConfirm"> {
  const definition = getVmPowerActionDefinition(action)
  const vmIdentifier = formatVmReference(vmid, vmName)

  return {
    title: definition.label,
    icon: definition.icon,
    description: definition.description(vmIdentifier),
    actionLabel: definition.label,
    variant: definition.dialogVariant,
  }
}

function toastVmPowerAction(
  promise: Promise<unknown>,
  action: VmPowerAction,
  vmid?: number | null,
  vmName?: string | null
) {
  const definition = getVmPowerActionDefinition(action)
  const vmIdentifier = formatVmReference(vmid, vmName)

  showSingleMutationToast({
    title: definition.loading,
    name: vmIdentifier,
    promise,
    successDescription: definition.success,
  })
}

export function useVmPowerActions({
  itemId,
  permissions,
  powerStatus,
  vmid,
  vmName,
  disabled,
}: UseVmPowerActionsOptions) {
  const powerAction = useVmPowerAction()
  const canPower = hasDirectInventoryCapability(permissions, "powerVm")
  const isPending = powerAction.isPending
  const isGloballyDisabled = disabled || isPending || !canPower

  const actions = VM_POWER_ACTION_DEFINITIONS.map((definition) => {
    const disabledReason = getVmPowerActionDisabledReason(
      definition.action,
      powerStatus
    )

    return {
      ...definition,
      disabled: isGloballyDisabled || disabledReason !== undefined,
      disabledReason,
    }
  })

  const openPowerAction = useCallback(
    (action: VmPowerAction, openConfirm: (config: ConfirmConfig) => void) => {
      if (!canPower) return
      if (getVmPowerActionDisabledReason(action, powerStatus)) return

      openConfirm({
        ...getVmPowerActionConfig(action, vmid, vmName),
        onConfirm: () => {
          const promise = powerAction
            .mutateAsync({ itemIds: [itemId], action })
            .then((result) =>
              assertSingleItemMutationSucceeded(
                result,
                `Failed to ${action} ${formatVmReference(vmid, vmName)}`
              )
            )
          toastVmPowerAction(promise, action, vmid, vmName)
        },
      })
    },
    [itemId, powerAction, canPower, powerStatus, vmName, vmid]
  )

  return {
    actions,
    canPower,
    isPending,
    isDisabled: isGloballyDisabled,
    cardDescription: "Start, shut down, reboot, or stop this virtual machine.",
    openPowerAction,
  }
}
