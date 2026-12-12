type WebAuthnOptions = Omit<
  PublicKeyCredentialRequestOptions,
  "challenge" | "allowCredentials"
> & {
  challenge: string
  allowCredentials?: Array<
    Omit<PublicKeyCredentialDescriptor, "id"> & { id: string }
  >
}
type U2FChallenge = {
  challenge: { appId: string; challenge: string }
  keys: Array<{ keyHandle: string; version: string }>
}
type U2FAssertion = {
  keyHandle: string
  clientData: string
  signatureData: string
  errorCode?: number
}
type LegacyU2F = {
  sign: (
    appId: string,
    challenge: string,
    keys: U2FChallenge["keys"],
    done: (response: U2FAssertion) => void
  ) => void
}
export type FactorMethod = "totp" | "recovery" | "yubico" | "webauthn" | "u2f"

export const factorLabels: Record<FactorMethod, string> = {
  totp: "Authenticator code",
  recovery: "Recovery key",
  yubico: "Yubico OTP",
  webauthn: "Security key or passkey",
  u2f: "Legacy U2F security key",
}

export class SecondFactorRequired extends Error {
  readonly methods: Array<FactorMethod>
  readonly webauthn?: WebAuthnOptions
  readonly u2f?: U2FChallenge
  constructor(
    readonly username: string,
    readonly challenge: string
  ) {
    super("Complete two-factor authentication")
    const encoded = challenge.split(":").at(1)
    if (!encoded?.startsWith("!tfa!"))
      throw new Error("Invalid Proxmox challenge")
    const factors = JSON.parse(decodeURIComponent(encoded.slice(5)))
    this.methods = (Object.keys(factorLabels) as Array<FactorMethod>).filter(
      (method) =>
        method === "recovery"
          ? Boolean(factors.recovery?.length)
          : Boolean(factors[method])
    )
    this.webauthn = factors.webauthn?.publicKey
    this.u2f = factors.u2f
    if (!this.methods.length)
      throw new Error(
        "No supported verification method is available for this account."
      )
  }
}

function fromBase64URL(value: string) {
  return Uint8Array.from(
    atob(value.replace(/-/g, "+").replace(/_/g, "/")),
    (ch) => ch.charCodeAt(0)
  )
}

function toBase64URL(value: ArrayBuffer) {
  return btoa(String.fromCharCode(...new Uint8Array(value)))
    .replace(/=/g, "")
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
}

async function webAuthnResponse(options: WebAuthnOptions | undefined) {
  if (!options || typeof PublicKeyCredential === "undefined")
    throw new Error(
      "Security key authentication is unavailable in this browser."
    )
  const assertion = await navigator.credentials.get({
    publicKey: {
      ...options,
      challenge: fromBase64URL(options.challenge),
      allowCredentials: options.allowCredentials?.map((cred) => ({
        ...cred,
        id: fromBase64URL(cred.id),
      })),
    },
  })
  if (
    !(assertion instanceof PublicKeyCredential) ||
    !(assertion.response instanceof AuthenticatorAssertionResponse)
  ) {
    throw new Error("Security key authentication was cancelled.")
  }
  return JSON.stringify({
    id: assertion.id,
    type: assertion.type,
    challenge: options.challenge,
    rawId: toBase64URL(assertion.rawId),
    response: {
      authenticatorData: toBase64URL(assertion.response.authenticatorData),
      clientDataJSON: toBase64URL(assertion.response.clientDataJSON),
      signature: toBase64URL(assertion.response.signature),
    },
  })
}

export async function secondFactorResponse(
  factor: SecondFactorRequired,
  method: FactorMethod,
  code: string
) {
  if (method === "webauthn") return webAuthnResponse(factor.webauthn)
  if (method !== "u2f") return code.trim()
  const api = (window as Window & { u2f?: LegacyU2F }).u2f
  if (!factor.u2f || !api)
    throw new Error(
      "This browser does not support legacy U2F keys. Use another configured verification method."
    )
  const { challenge, keys } = factor.u2f
  const response = await new Promise<U2FAssertion>((resolve) =>
    api.sign(challenge.appId, challenge.challenge, keys, resolve)
  )
  if (response.errorCode) throw new Error("Security key verification failed.")
  return JSON.stringify({
    keyHandle: response.keyHandle,
    clientData: response.clientData,
    signatureData: response.signatureData,
  })
}
