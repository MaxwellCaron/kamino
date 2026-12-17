import type {
  CapacityHistoryPoint,
  SharedStorageCapacity,
} from "@/lib/admin/admin-dashboard"

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@workspace/ui/components/table"
import {
  formatUsageBytes,
  sharedStorageHistoryKey,
} from "@/lib/admin/admin-dashboard"
import { NodeUsageAreaChart } from "@/components/admin/usage-charts"
import type { UsageHistoryTimeframe } from "@/lib/admin/admin-metrics-api"

const nameColumnClassName = "w-[min(12rem,28vw)] max-w-[12rem]"
const typeColumnClassName = "w-[min(7rem,18vw)] max-w-[7rem]"
const resourceColumnClassName = "px-3"

type SharedStorageHistorySeries = {
  storage: Array<CapacityHistoryPoint>
}

export function AdminSharedStorageTable({
  sharedStorages,
  sharedStorageHistoryByKey,
  timeframe,
  isHistoryLoading,
  unavailableMessage,
}: {
  sharedStorages: Array<SharedStorageCapacity>
  sharedStorageHistoryByKey: Map<string, SharedStorageHistorySeries>
  timeframe: UsageHistoryTimeframe
  isHistoryLoading: boolean
  unavailableMessage: string
}) {
  if (sharedStorages.length === 0) {
    return null
  }

  return (
    <div className="overflow-x-auto overflow-y-hidden border-t">
      <Table className="min-w-4xl table-fixed overflow-clip">
        <colgroup>
          <col className={nameColumnClassName} />
          <col className={typeColumnClassName} />
          <col />
        </colgroup>
        <TableHeader>
          <TableRow className="bg-muted hover:bg-muted">
            <TableHead className="pl-6 font-medium">Name</TableHead>
            <TableHead className="px-4 font-medium">Type</TableHead>
            <TableHead
              className={`${resourceColumnClassName} pr-6 font-medium`}
            >
              Storage
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {sharedStorages.map((storage) => {
            const history =
              sharedStorageHistoryByKey.get(sharedStorageHistoryKey(storage))
                ?.storage ?? []

            return (
              <TableRow
                className="relative hover:z-10"
                key={sharedStorageHistoryKey(storage)}
              >
                <TableCell
                  className="truncate pl-6 font-medium"
                  title={storage.storage}
                >
                  {storage.storage}
                </TableCell>
                <TableCell className="truncate px-4" title={storage.type}>
                  {storage.type}
                </TableCell>
                <TableCell className="w-full whitespace-normal px-3 pr-6">
                  <NodeUsageAreaChart
                    color="var(--chart-3)"
                    formatValue={formatUsageBytes}
                    history={history}
                    isLoading={isHistoryLoading}
                    label="Storage"
                    timeframe={timeframe}
                    total={storage.total}
                    unavailableMessage={unavailableMessage}
                    used={storage.used}
                  />
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}
