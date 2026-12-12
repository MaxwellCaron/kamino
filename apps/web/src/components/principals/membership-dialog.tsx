import type {
  ApiGroupMember,
  ApiPrincipal,
} from "@/lib/principals/principals-types"
import { AppDialog, AppDialogScrollBody } from "@/components/dialogs/app-dialog"
import {
  groupMembersQueryOptions,
  userGroupsQueryOptions,
} from "@/lib/principals/principals-api"
import { InlineErrorAlert } from "@/components/feedback/inline-error-alert"
import { SearchInputGroup } from "@/components/forms/search-input-group"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { UserGroupIcon } from "@hugeicons/core-free-icons"
import { formatPrincipalReference } from "@/lib/principals/principal-label"
import { useQuery } from "@tanstack/react-query"
import { useState } from "react"

export function MembershipDialog({
  open,
  onOpenChange,
  mode,
  principal,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  mode: "user-groups" | "group-members"
  principal: ApiPrincipal
}) {
  const isUser = mode === "user-groups"
  const title = isUser ? "Groups" : "Members"
  const { data, isLoading, error } = useQuery<Array<ApiGroupMember>>({
    ...(isUser
      ? userGroupsQueryOptions(principal.id)
      : groupMembersQueryOptions(principal.id)),
    enabled: open,
    staleTime: 0,
  })
  return (
    <AppDialog
      open={open}
      onOpenChange={onOpenChange}
      icon={UserGroupIcon}
      title={title}
      description={formatPrincipalReference(principal)}
    >
      <AppDialogScrollBody className="space-y-3">
        {isLoading ? (
          <Skeleton className="h-24 w-full" />
        ) : error ? (
          <InlineErrorAlert
            error={error}
            fallback={`Failed to load ${title.toLowerCase()}.`}
          />
        ) : !data?.length ? (
          <p className="text-sm text-muted-foreground">
            {isUser
              ? "This user belongs to no groups."
              : "This group has no members."}
          </p>
        ) : (
          <MembershipList title={title} items={data} />
        )}
      </AppDialogScrollBody>
    </AppDialog>
  )
}

function MembershipList({
  title,
  items,
}: {
  title: string
  items: Array<ApiGroupMember>
}) {
  const [search, setSearch] = useState("")
  const term = search.trim().toLowerCase()
  const matches = items.filter((item) =>
    [item.external_id, item.name, item.full_name, item.description].some(
      (field) => field?.toLowerCase().includes(term)
    )
  )
  return (
    <>
      <SearchInputGroup
        value={search}
        onValueChange={setSearch}
        placeholder={`Search ${title.toLowerCase()}...`}
        aria-label={`Search ${title.toLowerCase()}`}
        resultCount={matches.length}
      />
      {matches.length ? (
        <ul className="divide-y">
          {matches.map((item) => (
            <li key={item.id} className="space-y-1 py-2 text-sm break-words">
              <span className="font-medium">
                {formatPrincipalReference(item)}
              </span>
              {item.description && (
                <p className="text-muted-foreground">{item.description}</p>
              )}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-sm text-muted-foreground">No matches.</p>
      )}
    </>
  )
}
