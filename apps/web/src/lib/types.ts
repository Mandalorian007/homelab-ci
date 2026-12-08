/**
 * UI-facing data shapes. These are the services layer's view types (the same
 * JSON the /api/v1 routes return), imported type-only so nothing from the
 * server is bundled into client components. Only UI helpers live here.
 */
import type { DeployStatus } from "@/server/services/types"

export type {
  CreatedDeviceView,
  DeployLogLine,
  DeployLogsView,
  DeployStatus,
  DeployStep,
  DeployTrigger,
  DeployView,
  DeviceView,
  HomelabConfig,
  InstallationView,
  MeView,
  ServiceDetailView,
  ServiceState,
  ServiceView,
  StepStatus,
  Template,
} from "@/server/services/types"

export function isActiveStatus(status: DeployStatus): boolean {
  return status === "queued" || status === "running"
}

/** A device is online if it heartbeated in the last 60 s (matches the server). */
export const DEVICE_ONLINE_WINDOW_MS = 60_000

/** `owner/name` → its parts. */
export function splitRepo(fullName: string): { owner: string; name: string } {
  const [owner = "", name = ""] = fullName.split("/")
  return { owner, name }
}
