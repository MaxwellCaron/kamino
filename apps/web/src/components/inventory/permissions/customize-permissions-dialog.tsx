import {
  AppDialogContent,
  AppDialogHeaderTabs,
  AppDialogPrimaryButton,
  AppDialogScrollBody,
} from "@/components/dialogs/app-dialog"
import { Dialog, DialogFooter } from "@workspace/ui/components/dialog"
import type { InventoryAcl, RoleAssignments } from "@/lib/inventory/acl"
import { ItemDescription, ItemGroup } from "@workspace/ui/components/item"
import { Tabs, TabsContent, TabsTrigger } from "@workspace/ui/components/tabs"
import {
  roleDescription,
  searchPrivilegeSections,
} from "@/lib/inventory/permission-catalog"
import { InlineErrorAlert } from "@/components/feedback/inline-error-alert"
import { PermissionSwitchRow } from "./permission-switch-row"
import type { PrincipalOption } from "@/lib/inventory/inventory-types"
import { SearchInputGroup } from "@/components/forms/search-input-group"
import { Settings01Icon } from "@hugeicons/core-free-icons"
import { effectiveAclQueryOptions } from "@/lib/inventory/inventory-api"
import { nestedDialogAnimationClassName } from "@/lib/motion/animate"
import { useQuery } from "@tanstack/react-query"
import { useState } from "react"

export function CustomizePermissionsDialog({
  principal,
  acl,
  initial,
  itemId,
  onClose,
  onSave,
}: {
  principal: PrincipalOption
  acl: InventoryAcl
  initial: RoleAssignments
  itemId: string
  onClose: () => void
  onSave: (roles: RoleAssignments) => void
}) {
  const [roles, setRoles] = useState(initial)
  const [search, setSearch] = useState("")
  const effective = useQuery({
    ...effectiveAclQueryOptions(itemId, principal.label),
    enabled: principal.type === "user",
  })
  const deny = Object.hasOwn(roles, "NoAccess")
  const managed = new Set(Object.values(acl.privilege_roles))
  const assignableRoles = acl.roles.filter(
    (role) => role.roleid !== "NoAccess" && !managed.has(role.roleid)
  )
  const { sections, count } = searchPrivilegeSections(
    acl.roles.flatMap((role) => role.privs.split(",").filter(Boolean)),
    search
  )
  const existingRoles = new Set(acl.roles.map((role) => role.roleid))
  const grants = new Map<string, Array<string>>()
  for (const role of assignableRoles) {
    if (!Object.hasOwn(roles, role.roleid)) continue
    for (const privilege of role.privs.split(",")) {
      const sources = grants.get(privilege) ?? []
      sources.push(role.roleid)
      grants.set(privilege, sources)
    }
  }
  function changeRole(role: string, selected: boolean) {
    const next = { ...roles }
    if (selected) next[role] = roles[role] ?? true
    else delete next[role]
    setRoles(next)
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <Tabs defaultValue="roles" className="contents">
        <AppDialogContent
          open
          icon={Settings01Icon}
          showOverlay={false}
          className={nestedDialogAnimationClassName}
          headerAfter={
            <AppDialogHeaderTabs
              className="h-9 border-0"
              aria-label="Permission settings"
            >
              <TabsTrigger value="roles">Proxmox roles</TabsTrigger>
              <TabsTrigger value="privileges">
                Individual permissions
              </TabsTrigger>
            </AppDialogHeaderTabs>
          }
          title="Customize Permissions"
          description={`Update permissions for ${principal.label}.`}
        >
          <AppDialogScrollBody className="-mb-8 space-y-5 px-4">
            {deny && (
              <p className="text-sm text-muted-foreground">
                Proxmox has a NoAccess assignment for this principal at this
                path. Remove the direct assignment from the principal list to
                change access.
              </p>
            )}
            <TabsContent value="roles">
              {assignableRoles.length ? (
                <ItemGroup className="divide-y">
                  {assignableRoles.map((role) => (
                    <PermissionSwitchRow
                      key={role.roleid}
                      label={role.roleid}
                      description={roleDescription(role)}
                      checked={Object.hasOwn(roles, role.roleid)}
                      disabled={deny}
                      onChange={(checked) => changeRole(role.roleid, checked)}
                    />
                  ))}
                </ItemGroup>
              ) : (
                <p>No assignable roles.</p>
              )}
            </TabsContent>
            <TabsContent value="privileges" className="space-y-5">
              <SearchInputGroup
                value={search}
                onValueChange={setSearch}
                placeholder="Search permissions..."
                aria-label="Search permissions"
                resultCount={count}
              />
              {effective.error && (
                <InlineErrorAlert
                  error={effective.error}
                  fallback="Effective access is unavailable."
                />
              )}
              {sections.map(
                ({
                  label: section,
                  description: sectionDescription,
                  subsections,
                }) => (
                  <section key={section} className="grid gap-4 border-t pt-4">
                    <header>
                      <h3 className="text-base font-semibold">{section}</h3>
                      <p className="text-xs text-muted-foreground">
                        {sectionDescription}
                      </p>
                    </header>
                    {subsections.map(
                      ({
                        label: subsection,
                        description: subsectionDescription,
                        rows,
                      }) => (
                        <div key={subsection} className="grid gap-2">
                          {subsection && (
                            <div>
                              <h4 className="text-sm font-medium">
                                {subsection}
                              </h4>
                              <p className="text-xs text-muted-foreground">
                                {subsectionDescription}
                              </p>
                            </div>
                          )}
                          <ItemGroup className="divide-y">
                            {rows.map(({ id: priv, label, description }) => {
                              const role = acl.privilege_roles[priv]
                              const direct =
                                !!role && Object.hasOwn(roles, role)
                              const external = grants.get(priv) ?? []
                              const locked =
                                !role ||
                                (!acl.can_create_roles &&
                                  !existingRoles.has(role))
                              return (
                                <PermissionSwitchRow
                                  key={priv}
                                  label={label}
                                  title={priv}
                                  description={description}
                                  checked={
                                    !deny && (direct || external.length > 0)
                                  }
                                  disabled={
                                    deny ||
                                    external.length > 0 ||
                                    (locked && !direct)
                                  }
                                  onChange={(checked) =>
                                    changeRole(role, checked)
                                  }
                                  detail={
                                    <>
                                      {external.length > 0 && (
                                        <ItemDescription>
                                          Granted by {external.join(", ")}
                                        </ItemDescription>
                                      )}
                                      {effective.data && (
                                        <ItemDescription>
                                          Current effective access ·{" "}
                                          {Object.hasOwn(effective.data, priv)
                                            ? "Allow"
                                            : "Deny"}
                                        </ItemDescription>
                                      )}
                                      {locked &&
                                        !direct &&
                                        !external.length && (
                                          <ItemDescription>
                                            Requires a matching Proxmox role.
                                          </ItemDescription>
                                        )}
                                    </>
                                  }
                                />
                              )
                            })}
                          </ItemGroup>
                        </div>
                      )
                    )}
                  </section>
                )
              )}
              {!count && <p>No matching permissions.</p>}
            </TabsContent>
          </AppDialogScrollBody>
          <DialogFooter>
            <AppDialogPrimaryButton onClick={() => onSave(roles)}>
              Save
            </AppDialogPrimaryButton>
          </DialogFooter>
        </AppDialogContent>
      </Tabs>
    </Dialog>
  )
}
