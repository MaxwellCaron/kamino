import { GroupsPage, UsersPage } from "./principal-directory-page"
import { afterEach, expect, it, vi } from "vitest"
import { fireEvent, screen, within } from "@testing-library/react"
import { apiJson } from "@/lib/api/api-json"
import { renderWithQueryClient } from "@/test/test-utils"

vi.mock("@/lib/api/api-json", () => ({ apiJson: vi.fn() }))

afterEach(() => {
  vi.resetAllMocks()
})

it.each([
  {
    Page: UsersPage,
    kind: "users",
    subject: "student@ad",
    relation: "groups",
    item: "lab-group",
  },
  {
    Page: GroupsPage,
    kind: "groups",
    subject: "lab-group",
    relation: "members",
    item: "student@ad",
  },
])(
  "inspects $kind and their $relation with read-only requests",
  async ({ Page, kind, subject, relation, item }) => {
    vi.mocked(apiJson)
      .mockResolvedValueOnce([
        { id: "principal", external_id: subject, name: subject, member_count: 1 },
      ])
      .mockResolvedValueOnce([{ id: "member", external_id: item, name: item }])

    renderWithQueryClient(<Page />)
    const button = await screen.findByRole("button", {
      name: kind === "groups" ? `View members (1) for ${subject}` : `View groups for ${subject}`,
    })
    if (kind === "groups") expect(button).toHaveTextContent("1")
    fireEvent.click(button)
    const dialog = within(await screen.findByRole("dialog"))
    expect(await dialog.findByText(item)).toBeInTheDocument()
    fireEvent.change(dialog.getByRole("textbox"), {
      target: { value: "missing" },
    })
    expect(dialog.getByText("No matches.")).toBeInTheDocument()
    expect(
      screen.queryByRole("button", { name: /create|save|delete|edit/i })
    ).not.toBeInTheDocument()
    expect(
      vi
        .mocked(apiJson)
        .mock.calls.map(([path, , options]) => [path, options?.method ?? "GET"])
    ).toEqual([
      [`/api/v1/principals/${kind}`, "GET"],
      [`/api/v1/principals/${kind}/principal/${relation}`, "GET"],
    ])
  }
)
