import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@workspace/ui/components/card"
import type { ApiPrincipal } from "@/lib/principals/principals-types"
import type { AppTableFeatures } from "@/lib/data-table-types"
import { ArrowUpRight01Icon } from "@hugeicons/core-free-icons"
import type { ColumnDef } from "@tanstack/react-table"
import { HugeiconsIcon } from "@hugeicons/react"
import { Link } from "@tanstack/react-router"
import { SimpleDataTable } from "@/components/data-table/simple-data-table"
import { buttonVariants } from "@workspace/ui/components/button"

type AdminDashboardPrincipalsCardsProps = {
  groupColumns: Array<ColumnDef<AppTableFeatures, ApiPrincipal>>
  groupPreview: Array<ApiPrincipal>
  groupsError: Error | null
  isGroupsLoading: boolean
  userColumns: Array<ColumnDef<AppTableFeatures, ApiPrincipal>>
  userPreview: Array<ApiPrincipal>
  usersError: Error | null
  isUsersLoading: boolean
}

export function AdminDashboardPrincipalsCards({
  groupColumns,
  groupPreview,
  groupsError,
  isGroupsLoading,
  userColumns,
  userPreview,
  usersError,
  isUsersLoading,
}: AdminDashboardPrincipalsCardsProps) {
  return (
    <>
      <Card className="xl:col-span-5">
        <CardHeader>
          <CardTitle className="scroll-m-20 text-2xl font-semibold tracking-tight">
            Groups
          </CardTitle>
          <CardDescription className="text-sm text-muted-foreground">
            Up to five groups, sorted by name.
          </CardDescription>
          <CardAction>
            <Link to="/admin/principals/groups" className={buttonVariants()}>
              All Groups
              <HugeiconsIcon icon={ArrowUpRight01Icon} data-icon="inline-end" />
            </Link>
          </CardAction>
        </CardHeader>
        <CardContent className="px-0">
          <SimpleDataTable
            columns={groupColumns}
            data={groupPreview}
            error={groupsError}
            getRowId={(principal: ApiPrincipal) => principal.id}
            isLoading={isGroupsLoading}
          />
        </CardContent>
      </Card>

      <Card className="xl:col-span-7">
        <CardHeader>
          <CardTitle className="scroll-m-20 text-2xl font-semibold tracking-tight">
            Users
          </CardTitle>
          <CardDescription className="text-sm text-muted-foreground">
            Up to five users, sorted by name.
          </CardDescription>
          <CardAction>
            <Link to="/admin/principals/users" className={buttonVariants()}>
              All Users
              <HugeiconsIcon icon={ArrowUpRight01Icon} data-icon="inline-end" />
            </Link>
          </CardAction>
        </CardHeader>
        <CardContent className="px-0">
          <SimpleDataTable
            columns={userColumns}
            data={userPreview}
            error={usersError}
            getRowId={(principal: ApiPrincipal) => principal.id}
            isLoading={isUsersLoading}
          />
        </CardContent>
      </Card>
    </>
  )
}
