import {
  STATUS_ICONS,
  formatRequestStatus,
  getRequestStatusClassName,
} from "./request-presenters"
import { describe, expect, it } from "vitest"
import type { ApiRequestStatus } from "./request-types"

describe("request status badges", () => {
  const labels: Record<ApiRequestStatus, string> = {
    pending: "Pending",
    approved: "Approved",
    executing: "Executing",
    executed: "Executed",
    execution_failed: "Execution failed",
    outcome_unconfirmed: "Outcome unconfirmed",
    denied: "Denied",
    canceled: "Canceled",
  }

  for (const status of Object.keys(labels) as Array<ApiRequestStatus>) {
    it(`renders a label, icon and badge for ${status}`, () => {
      expect(formatRequestStatus(status)).toBe(labels[status])
      expect(STATUS_ICONS[status]).toBeDefined()
      expect(getRequestStatusClassName(status)).toBeTruthy()
    })
  }
})
