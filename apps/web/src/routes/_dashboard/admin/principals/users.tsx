import { UsersPage } from "@/components/principals/principal-directory-page"
import { createFileRoute } from "@tanstack/react-router"
import { pageTitle } from "@/lib/app-shell/page-title"
import { usersQueryOptions } from "@/lib/principals/principals-api"

export const Route = createFileRoute("/_dashboard/admin/principals/users")({
  staticData: {
    breadcrumb: { label: "Users" },
  },
  loader: ({ context }) => context.queryClient.prefetchQuery(usersQueryOptions),
  head: () => pageTitle("Users"),
  component: UsersPage,
})
