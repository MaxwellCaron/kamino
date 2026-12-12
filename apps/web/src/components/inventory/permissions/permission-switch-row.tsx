import {
  Item,
  ItemContent,
  ItemDescription,
  ItemTitle,
} from "@workspace/ui/components/item"
import type { ReactNode } from "react"
import { Switch } from "@workspace/ui/components/switch"
import { useId } from "react"

export function PermissionSwitchRow({
  label,
  description,
  detail,
  title,
  checked,
  disabled,
  onChange,
}: {
  label: string
  description: string
  detail?: ReactNode
  title?: string
  checked: boolean
  disabled: boolean
  onChange: (checked: boolean) => void
}) {
  const id = useId()
  return (
    <Item
      size="sm"
      render={<label htmlFor={id} />}
      className={
        disabled
          ? "flex-nowrap"
          : "cursor-pointer flex-nowrap hover:bg-muted/50"
      }
    >
      <ItemContent className="min-w-0">
        <ItemTitle title={title} className="break-all">
          {label}
        </ItemTitle>
        <ItemDescription id={id + "-description"}>
          {description}
        </ItemDescription>
        {detail}
      </ItemContent>
      <Switch
        nativeButton
        render={<button type="button" />}
        id={id}
        aria-label={label}
        aria-describedby={id + "-description"}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
      />
    </Item>
  )
}
