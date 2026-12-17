import {
  Add01Icon,
  ComputerIcon,
  FolderClosedIcon,
  Globe02Icon,
  PackageIcon,
  UserGroupIcon,
  UserIcon,
} from "@hugeicons/core-free-icons"
import { Button, buttonVariants } from "@workspace/ui/components/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@workspace/ui/components/card"
import { Item, ItemMedia, ItemTitle } from "@workspace/ui/components/item"
import type { AdminStats } from "@/lib/admin/admin-dashboard"
import { HugeiconsIcon } from "@hugeicons/react"
import { Link } from "@tanstack/react-router"
import { VNetDialog } from "@/components/sdn/vnet-dialog"
import { useInventoryDialogs } from "@/hooks/inventory/use-inventory-dialogs"
import { useState } from "react"

export function AdminDashboardHeader({
  stats,
  folderParentId,
}: {
  stats: AdminStats
  folderParentId?: string
}) {
  const { openCreateFolder, openCreateVm } = useInventoryDialogs()
  const [vnetOpen, setVnetOpen] = useState(false)
  const plusIcon = <HugeiconsIcon icon={Add01Icon} aria-hidden="true" />
  const cards = [
    {
      label: "Users",
      icon: UserIcon,
      value: stats.users,
      description: "Principal accounts with direct login or identity mapping.",
    },
    {
      label: "Groups",
      icon: UserGroupIcon,
      value: stats.groups,
      description: "Collections of principals sharing permissions and access.",
    },
    {
      label: "Folders",
      icon: FolderClosedIcon,
      value: stats.folders,
      description: "Inventory folders organizing and scoping infrastructure.",
      action: (
        <Button
          size="icon-sm"
          disabled={!folderParentId}
          onClick={() =>
            folderParentId && openCreateFolder({ parentId: folderParentId })
          }
        >
          {plusIcon}
          <span className="sr-only">Create folder</span>
        </Button>
      ),
    },
    {
      label: "VMs",
      icon: ComputerIcon,
      value: stats.vms,
      description: "Virtual machines provisioned and managed in the cluster.",
      action: (
        <Button
          size="icon-sm"
          onClick={() => openCreateVm({ initialFolderId: "" })}
        >
          {plusIcon}
          <span className="sr-only">Create VM</span>
        </Button>
      ),
    },
    {
      label: "VNets",
      icon: Globe02Icon,
      value: stats.vnets,
      description: "Virtual networks configured in Proxmox SDN.",
      action: (
        <Button size="icon-sm" onClick={() => setVnetOpen(true)}>
          {plusIcon}
          <span className="sr-only">Create VNet</span>
        </Button>
      ),
    },
    {
      label: "Pods",
      icon: PackageIcon,
      value: stats.pods,
      description: "Published pods in the catalog, including unlisted pods.",
      action: (
        <Link to="/pods/create" className={buttonVariants({ size: "icon-sm" })}>
          {plusIcon}
          <span className="sr-only">Create pod</span>
        </Link>
      ),
    },
  ]

  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle className="text-4xl font-extrabold tracking-tight text-balance">
            Admin Dashboard
          </CardTitle>
          <CardDescription>
            Platform statistics, principals overview, and cluster health.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-6 max-[22rem]:px-3">
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-3 lg:gap-6">
            {cards.map(({ label, icon, value, description, action }) => (
              <Item
                key={label}
                role="group"
                aria-label={label}
                variant="muted"
                className="relative h-full flex-col items-start overflow-hidden"
              >
                <div className="flex items-center gap-3.5">
                  <ItemMedia>
                    <HugeiconsIcon
                      icon={icon}
                      className="size-5 text-muted-foreground"
                      aria-hidden="true"
                    />
                  </ItemMedia>
                  <ItemTitle className="text-muted-foreground">
                    {label}
                  </ItemTitle>
                </div>
                <div className="flex min-h-15 w-full flex-col items-start gap-1">
                  <div className="flex w-full items-center justify-between">
                    <h3 className="scroll-m-20 text-2xl font-semibold tracking-tight">
                      {value ?? "—"}
                    </h3>
                    {action}
                  </div>
                  <div className="min-h-5">
                    <p className="text-sm wrap-anywhere text-muted-foreground">
                      {description}
                    </p>
                  </div>
                </div>
              </Item>
            ))}
          </div>
        </CardContent>
      </Card>
      <VNetDialog open={vnetOpen} onOpenChange={setVnetOpen} />
    </>
  )
}
