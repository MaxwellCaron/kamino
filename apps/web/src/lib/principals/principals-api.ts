import type { ApiGroupMember, ApiPrincipal } from "./principals-types"
import type {
  ApiManagementPermissionSection,
  ManagementPermissionKey,
} from "@/lib/auth/management-permissions"
import { apiJson, apiVoid } from "@/lib/api/api-json"
import { normalizeManagementPermissionGrants } from "@/lib/auth/management-permissions"

export type ApiGroupManagementAcl = {
  can_edit_bootstrap_only: boolean
  effective_grants: Array<ManagementPermissionKey>
  grants: Array<ManagementPermissionKey>
  group_id: string
  immutable: boolean
  sections: Array<ApiManagementPermissionSection>
}

export const usersQueryOptions = {
  queryKey: ["principals", "users"] as const,
  queryFn: (): Promise<Array<ApiPrincipal>> =>
    apiJson<Array<ApiPrincipal>>("/api/v1/principals/users", "fetch users"),
}

export const groupsQueryOptions = {
  queryKey: ["principals", "groups"] as const,
  queryFn: (): Promise<Array<ApiPrincipal>> =>
    apiJson<Array<ApiPrincipal>>("/api/v1/principals/groups", "fetch groups"),
}

export function groupMembersQueryOptions(groupId: string) {
  return {
    queryKey: ["principals", "groups", groupId, "members"] as const,
    queryFn: (): Promise<Array<ApiGroupMember>> =>
      apiJson<Array<ApiGroupMember>>(
        `/api/v1/principals/groups/${groupId}/members`,
        "fetch members"
      ),
    enabled: !!groupId,
  }
}

export function groupManagementAclQueryOptions(groupId: string) {
  return {
    queryKey: ["principals", "groups", groupId, "management-access"] as const,
    queryFn: (): Promise<ApiGroupManagementAcl> =>
      apiJson<ApiGroupManagementAcl>(
        `/api/v1/principals/groups/${groupId}/management-access`,
        "fetch management access"
      ),
    enabled: !!groupId,
  }
}

export async function updateGroupManagementAcl(
  groupId: string,
  grants: Array<ManagementPermissionKey>
): Promise<void> {
  await apiVoid(
    `/api/v1/principals/groups/${groupId}/management-access`,
    "update management access",
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        grants: normalizeManagementPermissionGrants(grants),
      }),
    }
  )
}

export function userGroupsQueryOptions(userId: string) {
  return {
    queryKey: ["principals", "users", userId, "groups"] as const,
    queryFn: (): Promise<Array<ApiGroupMember>> =>
      apiJson<Array<ApiGroupMember>>(
        `/api/v1/principals/users/${userId}/groups`,
        "fetch user groups"
      ),
    enabled: !!userId,
  }
}
