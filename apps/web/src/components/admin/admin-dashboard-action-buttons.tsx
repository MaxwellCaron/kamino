import * as React from "react"
import { Button, buttonVariants } from "@workspace/ui/components/button"
import { Card, CardContent } from "@workspace/ui/components/card"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@workspace/ui/components/dropdown-menu"
import {
  Globe02Icon,
  PackageAddIcon,
  ShieldKeyIcon,
} from "@hugeicons/core-free-icons"
import type { ApiPrincipal } from "@/lib/principals/principals-types"
import { GroupPermissionsDialog } from "@/components/principals/groups/group-permissions-dialog"
import { HugeiconsIcon } from "@hugeicons/react"
import { InlineErrorAlert } from "@/components/feedback/inline-error-alert"
import { Link } from "@tanstack/react-router"
import { Skeleton } from "@workspace/ui/components/skeleton"
import { VNetDialog } from "@/components/sdn/vnet-dialog"
import { getPrincipalBaseName } from "@/lib/principals/principal-label"
import { groupsQueryOptions } from "@/lib/principals/principals-api"
import { useItemDialogState } from "@/hooks/dialogs/use-item-dialog-state"
import { useQuery } from "@tanstack/react-query"

export function AdminDashboardActionButtons() {
  const access = useItemDialogState<ApiPrincipal>()
  const [groupMenuOpen, setGroupMenuOpen] = React.useState(false)
  const groups = useQuery({ ...groupsQueryOptions, enabled: groupMenuOpen })
  const [vnetDialogOpen, setVnetDialogOpen] = React.useState(false)

  return (
    <>
      <Card className="h-full">
        <CardContent className="grid h-full grid-cols-1 gap-2 sm:grid-cols-3 [&_button]:h-full [&_button]:min-h-14">
          <DropdownMenu open={groupMenuOpen} onOpenChange={setGroupMenuOpen}>
            <DropdownMenuTrigger
              render={
                <Button variant="outline">
                  <HugeiconsIcon
                    icon={ShieldKeyIcon}
                    data-icon="inline-start"
                    className="text-muted-foreground"
                  />
                  Manage Kamino access
                </Button>
              }
            />
            <DropdownMenuContent
              align="start"
              className="max-h-80 overflow-auto"
            >
              <DropdownMenuGroup>
                <DropdownMenuLabel>Choose a Proxmox group</DropdownMenuLabel>
                {groups.isLoading ? (
                  <Skeleton className="m-1 h-7 w-36" />
                ) : groups.error ? (
                  <InlineErrorAlert
                    error={groups.error}
                    fallback="Failed to load groups."
                  />
                ) : groups.data?.length ? (
                  groups.data.map((group) => (
                    <DropdownMenuItem
                      key={group.id}
                      onClick={() => access.openWith(group)}
                    >
                      {getPrincipalBaseName(group)}
                    </DropdownMenuItem>
                  ))
                ) : (
                  <DropdownMenuItem disabled>
                    No groups available
                  </DropdownMenuItem>
                )}
              </DropdownMenuGroup>
            </DropdownMenuContent>
          </DropdownMenu>
          <Button variant="outline" onClick={() => setVnetDialogOpen(true)}>
            <HugeiconsIcon
              icon={Globe02Icon}
              data-icon="inline-start"
              className="text-muted-foreground"
            />
            Create VNets
          </Button>
          <Link
            to="/pods/create"
            className={`${buttonVariants({ variant: "outline" })} h-full min-h-14`}
          >
            <HugeiconsIcon
              icon={PackageAddIcon}
              data-icon="inline-start"
              className="text-muted-foreground"
            />
            Create Pod
          </Link>
        </CardContent>
      </Card>

      {access.data && (
        <GroupPermissionsDialog
          key={access.dialogKey}
          group={access.data}
          open={access.open}
          onOpenChange={access.onOpenChange}
        />
      )}
      <VNetDialog open={vnetDialogOpen} onOpenChange={setVnetDialogOpen} />
    </>
  )
}
