import {
  NotebookIcon,
  UserAccountIcon,
  UserGroupIcon,
  UserIcon,
  UserQuestion01Icon,
} from "@hugeicons/core-free-icons"
import type { ApiPrincipal } from "@/lib/principals/principals-types"
import type { AppTableFeatures } from "@/lib/data-table-types"
import { Button } from "@workspace/ui/components/button"
import type { ColumnDef } from "@tanstack/react-table"
import { DataTableColumnHeader } from "@/components/data-table/data-table-column-header"
import { EnabledBadge } from "@workspace/ui/components/enabled-badge"
import { FacehashIcon } from "@workspace/ui/components/facehash"
import { HugeiconsIcon } from "@hugeicons/react"
import { getPrincipalBaseName } from "@/lib/principals/principal-label"

export function getUserColumns(
  viewMembership: (principal: ApiPrincipal) => void
): Array<ColumnDef<AppTableFeatures, ApiPrincipal>> {
  return [
    {
      accessorKey: "name",
      header: ({ column }) => (
        <DataTableColumnHeader
          column={column}
          icon={UserIcon}
          title="Username"
        />
      ),
      cell: ({ row: { original: user } }) => (
        <div className="mx-3 flex items-center gap-3">
          <FacehashIcon name={getPrincipalBaseName(user)} size={32} />
          <div className="flex min-w-0 flex-col gap-0.5">
            {getPrincipalBaseName(user)}
          </div>
        </div>
      ),
    },
    {
      accessorKey: "full_name",
      header: ({ column }) => (
        <DataTableColumnHeader
          column={column}
          icon={UserAccountIcon}
          title="Full Name"
        />
      ),
      cell: ({ row: { original: user } }) => (
        <p className="mx-3 text-wrap">
          {user.full_name?.trim() ? user.full_name : <span>—</span>}
        </p>
      ),
    },
    {
      accessorKey: "description",
      header: ({ column }) => (
        <DataTableColumnHeader
          column={column}
          icon={NotebookIcon}
          title="Description"
        />
      ),
      cell: ({ row: { original: user } }) => (
        <p className="mx-3 text-wrap">{user.description ?? "—"}</p>
      ),
    },
    {
      accessorKey: "status",
      header: ({ column }) => (
        <DataTableColumnHeader
          column={column}
          icon={UserQuestion01Icon}
          title="Status"
        />
      ),
      cell: ({ row: { original: user } }) => (
        <div className="mx-3">
          <EnabledBadge value={user.status} />
        </div>
      ),
    },
    {
      id: "membership",
      enableSorting: false,
      header: () => null,
      meta: { className: "w-0" },
      cell: ({ row: { original } }) => (
        <Button
          variant="ghost"
          size="sm"
          onClick={() => viewMembership(original)}
          aria-label={`View groups for ${getPrincipalBaseName(original)}`}
        >
          <HugeiconsIcon icon={UserGroupIcon} data-icon="inline-start" />
          Groups
        </Button>
      ),
    },
  ]
}
