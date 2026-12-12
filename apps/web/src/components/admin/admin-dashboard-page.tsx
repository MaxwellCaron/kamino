import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from "@workspace/ui/components/empty"
import { AdminClusterCard } from "@/components/admin/admin-cluster-card"
import { AdminDashboardActionButtons } from "@/components/admin/admin-dashboard-action-buttons"
import { AdminDashboardHeader } from "@/components/admin/admin-dashboard-header"
import { AdminDashboardPrincipalsCards } from "@/components/admin/admin-dashboard-principals-cards"
import { InlineErrorAlert } from "@/components/feedback/inline-error-alert"
import { useAdminDashboardData } from "@/hooks/dashboard/use-admin-dashboard-data"

export function AdminDashboardPage() {
  const dashboard = useAdminDashboardData()
  return (
    <div className="@container/main relative flex flex-1 flex-col gap-2">
      <div className="flex flex-col gap-4 px-4 py-4 md:gap-6 md:py-6 lg:px-6 xl:grid xl:grid-cols-12">
        {dashboard.state.error ? (
          <div className="xl:col-span-12">
            <InlineErrorAlert
              error={dashboard.state.error}
              fallback="Failed to load admin dashboard statistics."
              title="Statistics unavailable"
            />
          </div>
        ) : null}

        {dashboard.state.isEmpty ? (
          <Empty className="min-h-48 border xl:col-span-12">
            <EmptyHeader>
              <EmptyTitle>No managed resources yet</EmptyTitle>
              <EmptyDescription>
                Use the administrative actions below to start configuring
                Kamino.
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : null}

        <div className="xl:col-span-12">
          <AdminDashboardHeader {...dashboard.header} />
        </div>

        <div className="xl:col-span-12">
          <AdminDashboardActionButtons />
        </div>

        <AdminClusterCard {...dashboard.cluster} />

        <AdminDashboardPrincipalsCards {...dashboard.principals} />
      </div>
    </div>
  )
}
