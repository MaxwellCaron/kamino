import type { ApiPrincipal } from "@/lib/principals/principals-types"
import type { PrincipalOption } from "@/lib/inventory/inventory-types"
import { formatPrincipalReference } from "@/lib/principals/principal-label"

export function buildPrincipalOptions(
  users: Array<ApiPrincipal>,
  groups: Array<ApiPrincipal>
): Array<PrincipalOption> {
  const userIds = new Set(users.map((u) => u.id))
  return [...users, ...groups]
    .map(
      (p): PrincipalOption => ({
        id: p.id,
        type: userIds.has(p.id) ? "user" : "group",
        label: formatPrincipalReference(p),
        description: p.external_id,
      })
    )
    .sort((a, b) =>
      a.label.localeCompare(b.label, undefined, { sensitivity: "base" })
    )
}
