import { apiJson, apiVoid } from "@/lib/api/api-json"
import { expect, it, vi } from "vitest"
import { fireEvent, screen, waitFor, within } from "@testing-library/react"
import { InventoryPermissionsDialog } from "./permissions-dialog"
import { renderWithQueryClient } from "@/test/test-utils"

vi.mock("@/lib/api/api-json", () => ({ apiJson: vi.fn(), apiVoid: vi.fn() }))

it("resumes a partial submit without replaying the first principal’s update", async () => {
  vi.mocked(apiJson).mockResolvedValue({
    path: "/pool/class",
    users: [],
    groups: ["teachers", "learners"],
    roles: [{ roleid: "Viewer", privs: "VM.Audit" }],
    privilege_roles: {},
    can_create_roles: false,
    inherited_rules: [],
    rules: ["teachers", "learners"].map((ugid) => ({
      type: "group",
      ugid,
      roleid: "Viewer",
      propagate: 1,
      path: "/pool/class",
    })),
  })
  vi.mocked(apiVoid)
    .mockResolvedValueOnce(undefined)
    .mockRejectedValueOnce(new Error("Cluster unavailable"))
    .mockResolvedValueOnce(undefined)
  const close = vi.fn()
  renderWithQueryClient(
    <InventoryPermissionsDialog
      open
      itemId="folder"
      itemKind="folder"
      itemName="Class"
      onOpenChange={close}
    />
  )
  fireEvent.click(
    await screen.findByRole("button", { name: "Remove teachers" })
  )
  fireEvent.click(screen.getByRole("button", { name: "Remove learners" }))
  expect(apiVoid).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: "Submit" }))
  expect(await screen.findByText("Cluster unavailable")).toBeInTheDocument()
  fireEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", { name: "Submit" })
  )
  await waitFor(() => expect(close).toHaveBeenCalledWith(false))
  expect(
    vi
      .mocked(apiVoid)
      .mock.calls.map(([, , init]) => JSON.parse(String(init?.body)).subject)
  ).toEqual(["teachers", "learners", "learners"])
})

it("stages a native privilege edit until Submit and preserves the principal’s existing role", async () => {
  vi.mocked(apiVoid).mockReset()
  vi.mocked(apiJson).mockResolvedValue({
    path: "/pool/class",
    users: [],
    groups: ["learners"],
    roles: [
      { roleid: "Viewer", privs: "VM.Audit" },
      { roleid: "Administrator", privs: "VM.Audit,VM.Console" },
    ],
    privilege_roles: { "VM.Console": "KaminoVMConsole" },
    can_create_roles: true,
    inherited_rules: [],
    rules: [
      {
        type: "group",
        ugid: "learners",
        roleid: "Viewer",
        propagate: 0,
        path: "/pool/class",
      },
    ],
  })
  renderWithQueryClient(
    <InventoryPermissionsDialog
      open
      itemId="folder"
      itemKind="folder"
      itemName="Class"
      onOpenChange={vi.fn()}
    />
  )
  fireEvent.click(await screen.findByRole("button", { name: "Edit" }))
  const nested = within(
    await screen.findByRole("dialog", { name: "Customize Permissions" })
  )
  expect(nested.queryByLabelText("Deny")).toBeNull()
  expect(nested.queryByText("Propagation")).toBeNull()
  expect(nested.getByRole("tab", { name: "Proxmox roles" })).toHaveAttribute(
    "aria-selected",
    "true"
  )
  fireEvent.click(nested.getByText("Administrator", { exact: true }))
  expect(nested.getByRole("switch", { name: "Administrator" })).toBeChecked()
  fireEvent.click(nested.getByRole("switch", { name: "Administrator" }))
  fireEvent.click(nested.getByRole("tab", { name: "Individual permissions" }))
  fireEvent.change(
    nested.getByRole("textbox", { name: "Search permissions" }),
    { target: { value: "VM.Console" } }
  )
  fireEvent.click(nested.getByRole("switch", { name: "Open the console" }))
  fireEvent.click(nested.getByRole("button", { name: "Save" }))
  expect(apiVoid).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: "Submit" }))
  await waitFor(() => expect(apiVoid).toHaveBeenCalledTimes(1))
  expect(
    JSON.parse(String(vi.mocked(apiVoid).mock.calls[0]?.[2]?.body))
  ).toEqual({
    type: "group",
    subject: "learners",
    expected: { Viewer: false },
    roles: { Viewer: false },
    privileges: { "VM.Console": true },
  })
})
