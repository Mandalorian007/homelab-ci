/**
 * Every user action in the UI goes through this one client-side module:
 * Better Auth's client for sign-in and the device flow, and fetch() against
 * the /api/v1 routes for everything else.
 */
import { createAuthClient } from "better-auth/react"
import { deviceAuthorizationClient } from "better-auth/client/plugins"

import { normalizeUserCode, safeCallbackURL } from "./format"
import type { DeployLogsView, DeployView } from "./types"

export const authClient = createAuthClient({
  // Same origin as the web app; Better Auth is mounted at /api/auth.
  plugins: [deviceAuthorizationClient()],
})

export class ActionError extends Error {
  constructor(
    message: string,
    readonly status?: number
  ) {
    super(message)
    this.name = "ActionError"
  }
}

/** Call /api/v1. Errors come back as `{ error: { code, message } }`. */
async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    credentials: "same-origin",
    ...init,
    headers: { "content-type": "application/json", ...init?.headers },
  })
  if (!res.ok) {
    let message = `Request failed (${res.status})`
    try {
      const body = (await res.json()) as { error?: { message?: string } }
      if (body.error?.message) message = body.error.message
    } catch {}
    throw new ActionError(message, res.status)
  }
  return (await res.json()) as T
}

// ── Auth ────────────────────────────────────────────────────────────────────

export async function signInWithGitHub(callbackURL?: string | null) {
  const target = safeCallbackURL(callbackURL)
  const { error } = await authClient.signIn.social({
    provider: "github",
    callbackURL: target,
  })
  if (error) throw new ActionError(error.message ?? "Sign-in failed")
}

export async function signOut() {
  const { error } = await authClient.signOut()
  if (error) throw new ActionError(error.message ?? "Sign-out failed")
  // Full reload so no signed-in client state survives.
  window.location.assign(new URL("/sign-in", window.location.origin))
}

// ── Device flow (/device) ───────────────────────────────────────────────────

type DeviceFlowError = { error_description?: string; message?: string } | null | undefined

function deviceError(error: DeviceFlowError, fallback: string) {
  return new ActionError(error?.error_description || error?.message || fallback)
}

/**
 * Check that a user code exists and is still pending. Signed in, this also
 * claims the code for the current user (GET /api/auth/device), which Better
 * Auth requires before it can be approved or denied.
 */
export async function verifyDeviceCode(userCode: string): Promise<void> {
  const code = normalizeUserCode(userCode)
  const { data, error } = await authClient.device({ query: { user_code: code } })
  if (error) throw deviceError(error, "That code isn't valid. Check your terminal and try again.")
  if (data?.status !== "pending") throw new ActionError("That code has already been used.")
}

export async function approveDevice(userCode: string): Promise<void> {
  const code = normalizeUserCode(userCode)
  await verifyDeviceCode(code)
  const { error } = await authClient.device.approve({ userCode: code })
  if (error) throw deviceError(error, "Couldn't approve the device.")
}

export async function denyDevice(userCode: string): Promise<void> {
  const code = normalizeUserCode(userCode)
  await verifyDeviceCode(code)
  const { error } = await authClient.device.deny({ userCode: code })
  if (error) throw deviceError(error, "Couldn't deny the device.")
}

// ── Deploys ─────────────────────────────────────────────────────────────────

const servicePath = (owner: string, repo: string) =>
  `/services/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`

/** POST /services/{owner}/{repo}/redeploy → the new deploy's id. */
export async function redeploy(owner: string, repo: string): Promise<{ deployId: number }> {
  const deploy = await api<DeployView>(`${servicePath(owner, repo)}/redeploy`, { method: "POST" })
  return { deployId: deploy.id }
}

/** POST /services/{owner}/{repo}/rollback {sha?} → the new deploy's id. */
export async function rollback(
  owner: string,
  repo: string,
  sha?: string
): Promise<{ deployId: number }> {
  const deploy = await api<DeployView>(`${servicePath(owner, repo)}/rollback`, {
    method: "POST",
    body: JSON.stringify(sha ? { sha } : {}),
  })
  return { deployId: deploy.id }
}

/** GET /deploys/{id}/logs?after= — polled every 2 s by the log viewer. */
export async function fetchDeployLogs(id: number, after: number): Promise<DeployLogsView> {
  return api<DeployLogsView>(`/deploys/${id}/logs?after=${after}`)
}
