export type ApiVNet = {
  activation?: "applied" | "staged" | "pending_delete"
  vnet: string
  zone: string
  tag?: number
  alias?: string
  type?: string
  vlanaware?: boolean
  isolate_ports?: boolean
}

export type ApiSDNZone = {
  zone: string
  type?: string
}

export type CreateVNetInput = {
  vnet: string
  zone: string
  tag?: number
  alias?: string
  vlanaware?: boolean
  isolate_ports?: boolean
}

export type ApiCreateVNetFailure = {
  id: string
  error: string
}

export type ApiCreateVNetsResponse = {
  created: Array<string>
  failed: Array<ApiCreateVNetFailure>
}

export const vnetActivationLabels = {
  applied: "Applied",
  staged: "Staged",
  pending_delete: "Pending deletion",
} as const
