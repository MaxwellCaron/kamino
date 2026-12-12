export type RoleAssignments = Record<string, boolean>
export type NativeRule = {
  path: string
  type: "user" | "group"
  ugid: string
  roleid: string
  propagate: number
}
export type NativeAcl = {
  path: string
  users: Array<string>
  groups: Array<string>
  roles: Array<{ roleid: string; privs: string }>
  rules: Array<NativeRule>
  inherited_rules: Array<NativeRule>
  privilege_roles: Record<string, string>
  can_create_roles: boolean
}

export type NativeAclEdit = {
  type: "user" | "group"
  subject: string
  roles: RoleAssignments
  privileges?: RoleAssignments
  expected: RoleAssignments
}

export function assignedRoles(
  acl: NativeAcl,
  type: string,
  subject: string
): RoleAssignments {
  return Object.fromEntries(
    acl.rules
      .filter((rule) => rule.type === type && rule.ugid === subject)
      .map((rule) => [rule.roleid, Boolean(rule.propagate)])
  )
}

export function sameAssignments(left: RoleAssignments, right: RoleAssignments) {
  return (
    Object.keys(left).length === Object.keys(right).length &&
    Object.entries(left).every(([key, value]) => right[key] === value)
  )
}

export function privilegeEdit(acl: NativeAcl, desired: RoleAssignments) {
  const roles = { ...desired }
  const privileges: RoleAssignments = {}
  for (const [privilege, role] of Object.entries(acl.privilege_roles)) {
    if (Object.hasOwn(roles, role)) {
      privileges[privilege] = roles[role]!
      delete roles[role]
    }
  }
  return { roles, privileges }
}
