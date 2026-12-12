import type {
  FactorMethod,
  SecondFactorRequired,
} from "@/lib/auth/second-factor"
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@workspace/ui/components/field"
import { factorLabels, secondFactorResponse } from "@/lib/auth/second-factor"
import { AppActionButton } from "@/components/app-action-button"
import type { AuthSession } from "@/lib/auth/auth-types"
import { Button } from "@workspace/ui/components/button"
import { Input } from "@workspace/ui/components/input"
import { login } from "@/lib/auth/auth-session"
import { useMutation } from "@tanstack/react-query"
import { useState } from "react"

export function SecondFactorForm({
  factor,
  onSuccess,
  onBack,
}: {
  factor: SecondFactorRequired
  onSuccess: (session: AuthSession) => void
  onBack: () => void
}) {
  const [method, setMethod] = useState<FactorMethod>(factor.methods[0])
  const [code, setCode] = useState("")
  const verify = useMutation({
    mutationFn: async () => {
      const response = await secondFactorResponse(factor, method, code)
      return login({
        username: factor.username,
        password: method + ":" + response,
        challenge: factor.challenge,
      })
    },
    onSuccess,
  })
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        verify.mutate()
      }}
    >
      <FieldGroup>
        {factor.methods.length > 1 && (
          <Field>
            <FieldLabel htmlFor="factor-method">Verification method</FieldLabel>
            <select
              id="factor-method"
              className="h-9 rounded-md border bg-background px-2"
              value={method}
              onChange={(e) => {
                setMethod(e.target.value as FactorMethod)
                setCode("")
                verify.reset()
              }}
            >
              {factor.methods.map((m) => (
                <option value={m} key={m}>
                  {factorLabels[m]}
                </option>
              ))}
            </select>
          </Field>
        )}
        {method !== "webauthn" && method !== "u2f" && (
          <Field>
            <FieldLabel htmlFor="factor-code">
              {factorLabels[method]}
            </FieldLabel>
            <Input
              id="factor-code"
              type="text"
              autoComplete="one-time-code"
              inputMode={method === "totp" ? "numeric" : "text"}
              value={code}
              onChange={(event) => setCode(event.target.value)}
              required
            />
          </Field>
        )}
        {verify.error && (
          <FieldError role="alert">{verify.error.message}</FieldError>
        )}
        <AppActionButton
          type="submit"
          pending={verify.isPending}
          pendingLabel="Verifying…"
        >
          {method === "webauthn" || method === "u2f"
            ? factorLabels[method]
            : "Verify"}
        </AppActionButton>
        <Button type="button" variant="ghost" onClick={onBack}>
          Back to sign in
        </Button>
      </FieldGroup>
    </form>
  )
}
