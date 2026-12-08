import "server-only";
import { desc, eq, getTableColumns, inArray, type SQL } from "drizzle-orm";
import { getDb } from "../db";
import { deploys, devices, installations, repos, user } from "../db/schema";
import type { DeployView, DeviceView } from "./types";

export const ONLINE_WINDOW_MS = 60_000;

const iso = (d: Date | null | undefined) => (d ? d.toISOString() : null);

const deployColumns = {
  ...getTableColumns(deploys),
  repoFullName: repos.fullName,
  repoInstallationId: repos.installationId,
  deviceName: devices.name,
  triggeredByLogin: user.githubLogin,
  triggeredByName: user.name,
};

/** Selects deploys joined with what DeployView needs. */
export function selectDeploys(where: SQL | undefined, limit = 50) {
  return getDb()
    .select(deployColumns)
    .from(deploys)
    .innerJoin(repos, eq(repos.id, deploys.repoId))
    .leftJoin(devices, eq(devices.id, deploys.deviceId))
    .leftJoin(user, eq(user.id, deploys.triggeredBy))
    .where(where)
    .orderBy(desc(deploys.id))
    .limit(limit);
}

export type DeployRow = Awaited<ReturnType<typeof selectDeploys>>[number];

export function toDeployView(row: DeployRow): DeployView {
  return {
    id: row.id,
    repo: row.repoFullName,
    sha: row.sha,
    shortSha: row.sha.slice(0, 7),
    ref: row.ref,
    commitMessage: row.commitMessage,
    commitAuthor: row.commitAuthor,
    trigger: row.trigger,
    triggeredBy: row.triggeredByLogin ?? row.triggeredByName ?? null,
    template: row.config.template,
    target: row.target,
    device: row.deviceId && row.deviceName ? { id: row.deviceId, name: row.deviceName } : null,
    status: row.status,
    steps: row.steps,
    previousSha: row.previousSha,
    error: row.error,
    createdAt: row.createdAt.toISOString(),
    startedAt: iso(row.startedAt),
    finishedAt: iso(row.finishedAt),
    durationMs:
      row.startedAt && row.finishedAt ? row.finishedAt.getTime() - row.startedAt.getTime() : null,
  };
}

/** Load deploys by id, as views, newest first. */
export async function deployViewsByIds(ids: number[]): Promise<Map<number, DeployView>> {
  if (ids.length === 0) return new Map();
  const rows = await selectDeploys(inArray(deploys.id, ids), ids.length);
  return new Map(rows.map((r) => [r.id, toDeployView(r)]));
}

const deviceColumns = { ...getTableColumns(devices), installationLogin: installations.accountLogin };

export function selectDevices(where: SQL | undefined) {
  return getDb()
    .select(deviceColumns)
    .from(devices)
    .innerJoin(installations, eq(installations.id, devices.installationId))
    .where(where)
    .orderBy(installations.accountLogin, devices.name);
}

export type DeviceRow = Awaited<ReturnType<typeof selectDevices>>[number];

export function toDeviceView(row: DeviceRow, now = Date.now()): DeviceView {
  return {
    id: row.id,
    installationId: row.installationId,
    installationLogin: row.installationLogin,
    name: row.name,
    labels: row.labels,
    platform: row.platform,
    agentVersion: row.agentVersion,
    lastSeenAt: iso(row.lastSeenAt),
    online: row.lastSeenAt !== null && now - row.lastSeenAt.getTime() < ONLINE_WINDOW_MS,
    createdAt: row.createdAt.toISOString(),
  };
}
