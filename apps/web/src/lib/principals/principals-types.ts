export type ApiPrincipal = {
  id: string
  external_id: string
  name: string | null
  full_name: string | null
  description: string | null
  member_count?: number
  status?: boolean | null
}

export type ApiGroupMember = {
  id: string
  principal_type: "user" | "group"
  external_id: string
  name: string | null
  full_name: string | null
  description: string | null
}
