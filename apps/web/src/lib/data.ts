import "server-only"

import { redirect } from "next/navigation"

import * as services from "@/server/services"
import { getCurrentUser as getSessionUser } from "@/server/session"

import type {
  DeployLogsView,
  DeployView,
  DeviceView,
  MeView,
  ServiceDetailView,
  ServiceView,
} from "./types"

export type * from "./types"

/**
 * THE data seam for every page. Pages and server components read data only
 * through these functions; nothing else in src/app or src/components touches
 * the database or the services layer.
 *
 * Each function reads the Better Auth session (so it must render inside
 * <Suspense>), redirects to /sign-in when there's none, and calls into
 * src/server/services, which does the permission checks.
 */

/** The signed-in user, as the services layer sees them. Redirects when signed out. */
async function viewer() {
  const user = await getSessionUser()
  return { id: user.id }
}

/** Map the services layer's not_found to null, so pages can call notFound(). */
async function orNull<T>(p: Promise<T>): Promise<T | null> {
  try {
    return await p
  } catch (err) {
    if (services.isServiceError(err) && err.code === "not_found") return null
    throw err
  }
}

/** The signed-in user and the installations they can access (GET /me). */
export async function getCurrentUser(): Promise<MeView> {
  const v = await viewer()
  try {
    return await services.getMe(v)
  } catch (err) {
    // The session outlived its user row.
    if (services.isServiceError(err) && err.code === "unauthorized") redirect("/sign-in")
    throw err
  }
}

/** Enabled repos visible to the user, each with its latest deploy (GET /services). */
export async function listServices(): Promise<ServiceView[]> {
  return services.listServices(await viewer())
}

/**
 * A service, its recent deploys and whether the user may deploy it, or null
 * if the repo doesn't exist or the user can't read it (GET /services/{owner}/{repo}).
 */
export async function getService(owner: string, repo: string): Promise<ServiceDetailView | null> {
  return orNull(services.getService(await viewer(), owner, repo))
}

/** Deploy detail with steps, or null if missing / not visible (GET /deploys/{id}). */
export async function getDeploy(id: number): Promise<DeployView | null> {
  return orNull(services.getDeploy(await viewer(), id))
}

/**
 * Log lines with id > `after` (GET /deploys/{id}/logs?after=). Used for the
 * initial server render; the browser then polls via fetchDeployLogs in
 * src/lib/actions.ts.
 */
export async function getDeployLogs(id: number, after = 0): Promise<DeployLogsView | null> {
  return orNull(services.getDeployLogs(await viewer(), id, after))
}

/** Devices in the user's installations (GET /devices). */
export async function listDevices(): Promise<DeviceView[]> {
  return services.listDevices(await viewer())
}
