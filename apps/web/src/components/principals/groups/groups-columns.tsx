import {
  NotebookIcon,
  UserGroupIcon,
  UserIcon,
} from "@hugeicons/core-free-icons"
import type { ApiPrincipal } from "@/lib/principals/principals-types"
import type { AppTableFeatures } from "@/lib/data-table-types"
import { Button } from "@workspace/ui/components/button"
import type { ColumnDef } from "@tanstack/react-table"
import { DataTableColumnHeader } from "@/components/data-table/data-table-column-header"
import { getPrincipalBaseName } from "@/lib/principals/principal-label"

export function getGroupColumns(
  viewMembership: (principal: ApiPrincipal) => void
): Array<ColumnDef<AppTableFeatures, ApiPrincipal>> {
  return [
    {
      accessorKey: "name",
      header: ({ column }) => (
        <DataTableColumnHeader
          column={column}
          icon={UserGroupIcon}
          title="Name"
        />
      ),
      cell: ({ row: { original: group } }) => (
        <p className="mx-3">{group.name}</p>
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
      cell: ({ row: { original: group } }) => (
        <p className="mx-3 text-wrap">{group.description || "—"}</p>
      ),
    },
    {
      accessorKey: "member_count",
      header: ({ column }) => (
        <DataTableColumnHeader column={column} icon={UserIcon} title="Members" />
      ),
      cell: ({ row: { original } }) => (
        <Button
          variant="ghost"
          size="sm"
          onClick={() => viewMembership(original)}
          className="tabular-nums"
          aria-label={`View members (${original.member_count}) for ${getPrincipalBaseName(original)}`}
        >
          {original.member_count}
        </Button>
      ),
    },
  ]
}
