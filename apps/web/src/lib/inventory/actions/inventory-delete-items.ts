import type { ReactNode } from "react"

export type InventoryDeleteItem = {
  id: string
  name: string
  icon: ReactNode
  successDescription?: string
}
