import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@workspace/ui/components/card"
import { UserGroupIcon, UserIcon } from "@hugeicons/core-free-icons"
import {
  groupsQueryOptions,
  usersQueryOptions,
} from "@/lib/principals/principals-api"
import type { ApiPrincipal } from "@/lib/principals/principals-types"
import { Badge } from "@workspace/ui/components/badge"
import { DataTable } from "@/components/data-table/data-table"
import { HugeiconsIcon } from "@hugeicons/react"
import { MembershipDialog } from "@/components/principals/membership-dialog"
import { getGroupColumns } from "@/components/principals/groups/groups-columns"
import { getUserColumns } from "@/components/principals/users/users-columns"
import { useItemDialogState } from "@/hooks/dialogs/use-item-dialog-state"
import { useMemo } from "react"
import { useQuery } from "@tanstack/react-query"

function PrincipalDirectoryPage({ kind }: { kind: "users" | "groups" }) {
  const isUsers = kind === "users"
  const title = isUsers ? "Users" : "Groups"
  const { data, error, isLoading } = useQuery<Array<ApiPrincipal>>(
    isUsers ? usersQueryOptions : groupsQueryOptions
  )
  const membership = useItemDialogState<ApiPrincipal>()
  const columns = useMemo(
    () =>
      isUsers
        ? getUserColumns(membership.openWith)
        : getGroupColumns(membership.openWith),
    [isUsers, membership.openWith]
  )
  return (
    <div className="@container/main relative flex flex-1 flex-col gap-4 px-4 py-4 md:gap-6 md:py-6 lg:px-6">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <HugeiconsIcon
              icon={isUsers ? UserIcon : UserGroupIcon}
              className="size-7 text-muted-foreground"
            />
            <h1 className="text-4xl font-extrabold tracking-tight">{title}</h1>
            {data && !error && (
              <Badge variant="outline" className="tabular-nums">
                {data.length}
              </Badge>
            )}
          </CardTitle>
        </CardHeader>
        <CardContent className="px-0">
          <DataTable
            columns={columns}
            data={data ?? []}
            features={{ loading: isLoading, sorting: true }}
            initialSorting={[{ id: "name", desc: false }]}
            error={error}
            searchLabel={`Search ${kind}`}
            getRowId={(principal: ApiPrincipal) => principal.id}
          />
        </CardContent>
      </Card>
      {membership.data && (
        <MembershipDialog
          key={membership.dialogKey}
          mode={isUsers ? "user-groups" : "group-members"}
          principal={membership.data}
          open={membership.open}
          onOpenChange={membership.onOpenChange}
        />
      )}
    </div>
  )
}

export function UsersPage() {
  return <PrincipalDirectoryPage kind="users" />
}
export function GroupsPage() {
  return <PrincipalDirectoryPage kind="groups" />
}
