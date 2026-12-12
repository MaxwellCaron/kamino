import { GroupsPage } from "@/components/principals/principal-directory-page"
import { createFileRoute } from "@tanstack/react-router"
import { groupsQueryOptions } from "@/lib/principals/principals-api"
import { pageTitle } from "@/lib/app-shell/page-title"

export const Route = createFileRoute("/_dashboard/admin/principals/groups")({
  staticData: {
    breadcrumb: { label: "Groups" },
  },
  loader: ({ context }) =>
    context.queryClient.prefetchQuery(groupsQueryOptions),
  head: () => pageTitle("Groups"),
  component: GroupsPage,
})
