import {
  AppDialogContent,
  AppDialogPrimaryButton,
  AppDialogScrollBody,
} from "@/components/dialogs/app-dialog"
import {
  Cancel01Icon,
  ChevronDownIcon,
  LockedIcon,
  Search01Icon,
  Settings01Icon,
  UserGroupIcon,
  UserIcon,
} from "@hugeicons/core-free-icons"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@workspace/ui/components/collapsible"
import { Dialog, DialogFooter } from "@workspace/ui/components/dialog"
import type {
  InventoryAcl,
  InventoryAclEdit,
  RoleAssignments,
} from "@/lib/inventory/acl"
import type {
  InventoryPermissionsDialogProps,
  PrincipalOption,
} from "@/lib/inventory/inventory-types"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemMedia,
  ItemTitle,
} from "@workspace/ui/components/item"
import {
  assignedRoles,
  privilegeEdit,
  sameAssignments,
} from "@/lib/inventory/acl"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { AddPrincipalsDialog } from "./add-principals-popup"
import { AppEmptyState } from "@/components/feedback/app-empty-state"
import { Badge } from "@workspace/ui/components/badge"
import { Button } from "@workspace/ui/components/button"
import { CustomizePermissionsDialog } from "./customize-permissions-dialog"
import { HugeiconsIcon } from "@hugeicons/react"
import { InlineErrorAlert } from "@/components/feedback/inline-error-alert"
import { SearchInputGroup } from "@/components/forms/search-input-group"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { formatVmReference } from "@/lib/vms/vm-reference"
import { inventoryAclQueryOptions } from "@/lib/inventory/inventory-api"
import { nestedDialogAnimationClassName } from "@/lib/motion/animate"
import { useState } from "react"
import { useUpdateInventoryAcl } from "@/hooks/inventory/use-inventory-actions"

function PermissionsEditor({
  acl: live,
  itemId,
  onSaved,
}: {
  acl: InventoryAcl
  itemId: string
  onSaved: () => void
}) {
  const [acl, setAcl] = useState(live)
  const [failedId, setFailedId] = useState<string | null>(null)
  const [reloadError, setReloadError] = useState<Error | null>(null)
  const client = useQueryClient()
  const [draft, setDraft] = useState<Record<string, RoleAssignments | null>>({})
  const [edit, setEdit] = useState<PrincipalOption | null>(null)
  const [adding, setAdding] = useState(false)
  const [search, setSearch] = useState("")
  const [saving, setSaving] = useState(false)
  const mutation = useUpdateInventoryAcl()
  const options = new Map<string, PrincipalOption>()
  const add = (label: string, type: PrincipalOption["type"]) => {
    const id = type + ":" + label
    options.set(id, { id, label, type, description: type })
  }
  acl.users.forEach((name) => add(name, "user"))
  acl.groups.forEach((name) => add(name, "group"))
  for (const rule of [...acl.rules, ...acl.inherited_rules])
    add(rule.ugid, rule.type)
  const sections = new Map<string, Array<PrincipalOption>>()
  const available: Array<string> = []
  let configured = 0
  let count = 0
  const changes: Array<InventoryAclEdit> = []
  for (const principal of options.values()) {
    const { id, label, type } = principal
    const original = assignedRoles(acl, type, label)
    const inherited = acl.inherited_rules.filter(
      (r) => r.ugid === label && r.type === type
    )
    const desired = Object.hasOwn(draft, id)
      ? draft[id]
      : Object.keys(original).length
        ? original
        : null
    if (!sameAssignments(original, desired ?? {}))
      changes.push({
        type,
        subject: label,
        expected: original,
        ...privilegeEdit(acl, desired ?? {}),
      })
    if (!desired && !inherited.length) {
      available.push(id)
      continue
    }
    configured++
    if (
      ![label, type, ...inherited.map((r) => r.path)].some((text) =>
        text.toLowerCase().includes(search.trim().toLowerCase())
      )
    )
      continue
    const group =
      (desired ? "" : "Inherited ") + (type === "group" ? "Groups" : "Users")
    const items = sections.get(group) ?? []
    items.push(principal)
    sections.set(group, items)
    count++
  }
  async function submit() {
    setSaving(true)
    try {
      for (const change of changes) {
        const id = change.type + ":" + change.subject
        setFailedId(id)
        await mutation.mutateAsync({ itemId, edit: change })
        const updated = draft[id] ?? {}
        setAcl((previous) => ({
          ...previous,
          rules: [
            ...previous.rules.filter(
              (rule) =>
                rule.type !== change.type || rule.ugid !== change.subject
            ),
            ...Object.entries(updated).map(([roleid, propagate]) => ({
              path: previous.path,
              type: change.type,
              ugid: change.subject,
              roleid,
              propagate: Number(propagate),
            })),
          ],
        }))
      }
      onSaved()
    } catch {
      // Each completed principal already has its confirmed assignments as the next baseline.
    } finally {
      setSaving(false)
    }
  }
  async function reloadFailedPrincipal() {
    if (!failedId) return
    const principal = options.get(failedId)
    if (!principal) return
    setReloadError(null)
    const fresh = await client.fetchQuery({
      ...inventoryAclQueryOptions(itemId),
      staleTime: 0,
    })
    const matches = (rule: InventoryAcl["rules"][number]) =>
      rule.type === principal.type && rule.ugid === principal.label
    setAcl((previous) => ({
      ...fresh,
      rules: [
        ...previous.rules.filter((rule) => !matches(rule)),
        ...fresh.rules.filter(matches),
      ],
    }))
    setDraft((previous) => {
      const next = { ...previous }
      delete next[failedId]
      return next
    })
    mutation.reset()
    setEdit(principal)
    setFailedId(null)
  }
  return (
    <>
      <div className="flex justify-between gap-2">
        <SearchInputGroup
          value={search}
          onValueChange={setSearch}
          placeholder="Search configured principals..."
          aria-label="Search configured principals"
          resultCount={count}
        />
        <AddPrincipalsDialog
          availablePrincipalIds={available}
          principalMap={options}
          open={adding}
          onOpenChange={setAdding}
          disabled={saving}
          onAdd={(ids) => {
            setDraft({ ...draft, [ids[0]]: {} })
            setAdding(false)
          }}
        />
      </div>
      <AppDialogScrollBody className="-mb-6">
        <div className="flex flex-col gap-6">
          {["Inherited Groups", "Inherited Users", "Groups", "Users"].map(
            (section) => {
              const items = sections.get(section)
              return (
                items && (
                  <Collapsible key={section} defaultOpen>
                    <CollapsibleTrigger className="flex w-full items-center justify-between rounded-2xl px-1 py-1 text-left">
                      <span className="flex items-center gap-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">
                        {section}
                        <Badge variant="outline">{items.length}</Badge>
                      </span>
                      <HugeiconsIcon
                        icon={ChevronDownIcon}
                        className="size-4"
                      />
                    </CollapsibleTrigger>
                    <CollapsibleContent className="pt-1">
                      <ItemGroup>
                        {items.map((p) => {
                          const sources = [
                            ...new Set(
                              acl.inherited_rules
                                .filter(
                                  (r) => r.ugid === p.label && r.type === p.type
                                )
                                .map((r) => r.path)
                            ),
                          ]
                          return (
                            <Item key={p.id} variant="muted">
                              <ItemMedia variant="icon">
                                <HugeiconsIcon
                                  icon={
                                    p.type === "group"
                                      ? UserGroupIcon
                                      : UserIcon
                                  }
                                />
                              </ItemMedia>
                              <ItemContent>
                                <ItemTitle>{p.label}</ItemTitle>
                                <ItemDescription>
                                  {p.type === "group" ? "Group" : "User"}
                                  {sources.length > 0 &&
                                    " · Inherited from " + sources.join(", ")}
                                </ItemDescription>
                              </ItemContent>
                              <ItemActions>
                                <Button
                                  size="xs"
                                  variant="outline"
                                  disabled={saving}
                                  onClick={() => setEdit(p)}
                                >
                                  <HugeiconsIcon
                                    icon={Settings01Icon}
                                    data-icon="inline-start"
                                  />
                                  Edit
                                </Button>
                                <Button
                                  size="icon-xs"
                                  variant="destructive"
                                  aria-label={`Remove ${p.label}`}
                                  disabled={
                                    saving || section.startsWith("Inherited")
                                  }
                                  onClick={() =>
                                    setDraft({ ...draft, [p.id]: null })
                                  }
                                >
                                  <HugeiconsIcon icon={Cancel01Icon} />
                                </Button>
                              </ItemActions>
                            </Item>
                          )
                        })}
                      </ItemGroup>
                    </CollapsibleContent>
                  </Collapsible>
                )
              )
            }
          )}
        </div>
        {!count && (
          <AppEmptyState
            className="border"
            icon={configured ? Search01Icon : UserGroupIcon}
            title={
              configured ? "No Matching Principals" : "No Principals Configured"
            }
            description={
              configured
                ? "No added principals match your search."
                : "Add a user or group to configure permissions for this item."
            }
          />
        )}
      </AppDialogScrollBody>
      {edit && (
        <CustomizePermissionsDialog
          principal={edit}
          acl={acl}
          itemId={itemId}
          initial={
            Object.hasOwn(draft, edit.id)
              ? (draft[edit.id] ?? {})
              : assignedRoles(acl, edit.type, edit.label)
          }
          onClose={() => setEdit(null)}
          onSave={(roles) => {
            setDraft({ ...draft, [edit.id]: roles })
            setEdit(null)
          }}
        />
      )}
      {reloadError && (
        <InlineErrorAlert
          error={reloadError}
          fallback="Could not reload permissions."
        />
      )}
      {mutation.error && (
        <>
          <InlineErrorAlert
            error={mutation.error}
            fallback="Could not save permissions."
          />
          <Button
            variant="outline"
            onClick={() =>
              void reloadFailedPrincipal().catch((error: Error) =>
                setReloadError(error)
              )
            }
          >
            Reload {failedId && options.get(failedId)?.label} for review
          </Button>
        </>
      )}
      <DialogFooter>
        <AppDialogPrimaryButton
          disabled={!changes.length}
          pending={saving}
          onClick={() => void submit()}
        >
          Submit
        </AppDialogPrimaryButton>
      </DialogFooter>
    </>
  )
}
export function InventoryPermissionsDialog({
  open,
  onOpenChange,
  itemId,
  itemName,
  itemKind,
  itemVmid,
}: InventoryPermissionsDialogProps) {
  const acl = useQuery({
    ...inventoryAclQueryOptions(itemId),
    enabled: open && !!itemId,
    staleTime: 0,
  })
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <AppDialogContent
        open={open}
        icon={LockedIcon}
        title="Permissions"
        className={nestedDialogAnimationClassName}
        description={
          itemKind === "vm"
            ? `Add or remove principals from ${formatVmReference(itemVmid, itemName)}.`
            : `Add or remove principals from the ${itemKind} "${itemName}".`
        }
      >
        {acl.isLoading || (acl.isFetching && !acl.isFetchedAfterMount) ? (
          <Skeleton className="h-28 w-full" />
        ) : acl.error || !acl.data ? (
          <>
            <InlineErrorAlert
              error={acl.error}
              fallback="Could not load Proxmox assignments."
            />
            <Button variant="outline" onClick={() => void acl.refetch()}>
              Reload
            </Button>
          </>
        ) : (
          <PermissionsEditor
            key={itemId}
            acl={acl.data}
            itemId={itemId}
            onSaved={() => onOpenChange(false)}
          />
        )}
      </AppDialogContent>
    </Dialog>
  )
}
