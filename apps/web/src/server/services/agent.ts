import "server-only";
import { and, eq, sql } from "drizzle-orm";
import { getDb, type Database } from "../db";
import {
  deployLogs,
  deploys,
  devices,
  installations,
  repos,
  TERMINAL_STATUSES,
  type DeployStatus,
  type DeployStep,
} from "../db/schema";
import { isAccountAllowed } from "../env";
import { mintRepoReadToken } from "../github/app";
import { syncCheckRun } from "../github/checks";
import {
  AGENT_TOKEN_PREFIX,
  hashAgentToken,
  lockInstallationDevices,
  normalizeLabels,
  otherDevices,
} from "./devices";
import { conflict, notFound } from "./errors";
import type { AgentJobView } from "./types";

/** The device behind an agent token. */
export type AgentDevice = {
  id: string;
  installationId: number;
  name: string;
  labels: string[];
};

export const MAX_LOG_LINES_PER_REQUEST = 1000;
export const MAX_LOG_LINE_LENGTH = 8192;
const MAX_ERROR_LENGTH = 4000;

/** Resolve an `hlagent_…` token to its device. Returns null when invalid or revoked. */
export async function authenticateAgent(token: string): Promise<AgentDevice | null> {
  if (!token.startsWith(AGENT_TOKEN_PREFIX) || token.length > 200) return null;
  const [row] = await getDb()
    .select({
      id: devices.id,
      installationId: devices.installationId,
      name: devices.name,
      labels: devices.labels,
      suspendedAt: installations.suspendedAt,
      accountLogin: installations.accountLogin,
    })
    .from(devices)
    .innerJoin(installations, eq(installations.id, devices.installationId))
    .where(eq(devices.tokenHash, hashAgentToken(token)))
    .limit(1);
  if (!row || row.suspendedAt || !isAccountAllowed(row.accountLogin)) return null;
  return { id: row.id, installationId: row.installationId, name: row.name, labels: row.labels };
}

export type HeartbeatResult = {
  /** The labels the device has now. */
  labels: string[];
  /** Requested labels that were dropped because another device in the installation has that name. */
  rejectedLabels: string[];
};

/**
 * Record that the agent is alive, with its version and platform. When
 * `labels` is sent, it replaces the device's labels, except that a label
 * equal to another device's name in the same installation is dropped (the
 * rest are kept and the heartbeat still succeeds).
 */
export async function heartbeat(
  device: AgentDevice,
  input: { version?: string; platform?: string; labels?: string[] },
): Promise<HeartbeatResult> {
  const requested = input.labels !== undefined ? normalizeLabels(input.labels) : undefined;
  return getDb().transaction(async (tx) => {
    let labels = device.labels;
    let rejectedLabels: string[] = [];
    if (requested !== undefined) {
      await lockInstallationDevices(tx, device.installationId);
      const others = await otherDevices(tx, device.installationId, device.id);
      labels = requested.filter((l) => !others.names.has(l));
      rejectedLabels = requested.filter((l) => others.names.has(l));
    }
    const [row] = await tx
      .update(devices)
      .set({
        lastSeenAt: new Date(),
        ...(input.version !== undefined ? { agentVersion: input.version.slice(0, 64) } : {}),
        ...(input.platform !== undefined ? { platform: input.platform.slice(0, 64) } : {}),
        ...(requested !== undefined ? { labels } : {}),
      })
      .where(eq(devices.id, device.id))
      .returning({ labels: devices.labels });
    return { labels: row?.labels ?? labels, rejectedLabels };
  });
}

type Executor = Pick<Database, "execute">;

/**
 * Atomically move the next eligible queued deploy to `running` for this
 * device, and return its id (or null). Eligible means:
 * - the repo is in the device's installation (and it isn't suspended)
 * - the deploy's target is the device's name, or one of its labels that
 *   isn't another device's name in the installation (the label rules in
 *   devices.ts prevent that; this guards rows written before them)
 * - the repo has no running deploy and no older queued deploy
 * Uses FOR UPDATE SKIP LOCKED so concurrent agents never claim the same row;
 * a partial unique index backs the one-running-deploy-per-repo rule.
 */
export async function claimNextDeployId(tx: Executor, device: AgentDevice): Promise<number | null> {
  const labels = device.labels.length > 0 ? device.labels : [device.name];
  const rows = await tx.execute<{ id: number }>(sql`
    WITH candidate AS (
      SELECT d.id
      FROM ${deploys} d
      JOIN ${repos} r ON r.id = d.repo_id
      JOIN ${installations} i ON i.id = r.installation_id
      WHERE d.status = 'queued'
        AND r.installation_id = ${device.installationId}
        AND i.suspended_at IS NULL
        AND (
          d.target = ${device.name}
          OR (
            d.target IN ${labels}
            AND NOT EXISTS (
              SELECT 1 FROM ${devices} o
              WHERE o.installation_id = ${device.installationId} AND o.name = d.target AND o.id <> ${device.id}
            )
          )
        )
        AND NOT EXISTS (
          SELECT 1 FROM ${deploys} x WHERE x.repo_id = d.repo_id AND x.status = 'running'
        )
        AND NOT EXISTS (
          SELECT 1 FROM ${deploys} y WHERE y.repo_id = d.repo_id AND y.status = 'queued' AND y.id < d.id
        )
      ORDER BY d.id
      LIMIT 1
      FOR UPDATE OF d SKIP LOCKED
    )
    UPDATE ${deploys} AS u
    SET status = 'running', device_id = ${device.id}, started_at = now()
    FROM candidate
    WHERE u.id = candidate.id AND u.status = 'queued'
    RETURNING u.id
  `);
  const first = (rows as unknown as { id: number }[])[0];
  return first ? Number(first.id) : null;
}

function isUniqueViolation(err: unknown): boolean {
  for (let e: unknown = err; e && typeof e === "object"; e = (e as { cause?: unknown }).cause) {
    if ((e as { code?: string }).code === "23505") return true;
  }
  return false;
}

export type ClaimDeps = {
  mintToken: typeof mintRepoReadToken;
  syncCheckRun: typeof syncCheckRun;
};

const defaultDeps: ClaimDeps = { mintToken: mintRepoReadToken, syncCheckRun };

/** The deploy error when the control plane can't mint a clone token. */
export function cloneTokenError(err: unknown): string {
  const detail = err instanceof Error ? err.message : String(err);
  return `The control plane could not get a clone token for this repo from GitHub: ${detail.slice(0, 500)}. Check the GitHub App settings (GITHUB_APP_ID, GITHUB_APP_PRIVATE_KEY) and that the App is installed on the repo, then redeploy.`;
}

/**
 * GitHub errors worth retrying: 5xx and rate limits. The claim rolls back and
 * the deploy stays queued. Anything else (no App credentials, 401/403/404/422)
 * won't fix itself, so the deploy fails instead.
 */
export function isRetryableMintError(err: unknown): boolean {
  const status = typeof err === "object" && err !== null ? (err as { status?: unknown }).status : undefined;
  return typeof status === "number" && (status >= 500 || status === 429);
}

type ClaimOutcome = { job: AgentJobView } | { failedId: number } | null;

/**
 * Claim the next job for this device, or null when there's nothing to do.
 * The clone token is minted inside the transaction. If GitHub is briefly
 * unavailable (see isRetryableMintError), the claim rolls back, the deploy
 * stays queued and the error is thrown. Any other failure (GitHub App not
 * configured, App uninstalled, GitHub refusing) marks the deploy failed with
 * a clear error and returns null: leaving it queued would make every claim
 * fail on the same deploy forever and block the device's queue behind it.
 */
export async function claimJob(device: AgentDevice, deps: ClaimDeps = defaultDeps): Promise<AgentJobView | null> {
  const db = getDb();
  let outcome: ClaimOutcome;
  try {
    outcome = await db.transaction(async (tx): Promise<ClaimOutcome> => {
      const id = await claimNextDeployId(tx, device);
      if (id === null) return null;
      const [row] = await tx
        .select({
          id: deploys.id,
          sha: deploys.sha,
          ref: deploys.ref,
          config: deploys.config,
          previousSha: deploys.previousSha,
          trigger: deploys.trigger,
          fullName: repos.fullName,
          installationId: repos.installationId,
        })
        .from(deploys)
        .innerJoin(repos, eq(repos.id, deploys.repoId))
        .where(eq(deploys.id, id));
      const repoName = row.fullName.split("/")[1];
      let token: Awaited<ReturnType<ClaimDeps["mintToken"]>>;
      try {
        token = await deps.mintToken(row.installationId, repoName);
      } catch (err) {
        if (isRetryableMintError(err)) throw err;
        console.error(`[homelab-ci] could not mint a clone token for deploy #${id} (${row.fullName}):`, err);
        const error = cloneTokenError(err);
        await tx
          .update(deploys)
          .set({ status: "failed", error: error.slice(0, MAX_ERROR_LENGTH), finishedAt: new Date() })
          .where(eq(deploys.id, id));
        await tx.insert(deployLogs).values({ deployId: id, ts: new Date(), stream: "system", line: error });
        return { failedId: id };
      }
      return {
        job: {
          id: row.id,
          repo: row.fullName,
          sha: row.sha,
          ref: row.ref,
          config: row.config,
          previousSha: row.previousSha,
          trigger: row.trigger,
          cloneToken: token.token,
          cloneTokenExpiresAt: token.expiresAt,
          cloneUrl: `https://github.com/${row.fullName}.git`,
        },
      };
    });
  } catch (err) {
    // Another agent won the race for this repo's running slot.
    if (isUniqueViolation(err)) return null;
    throw err;
  }
  if (outcome === null) return null;
  if ("failedId" in outcome) {
    await deps.syncCheckRun(outcome.failedId);
    return null;
  }
  await getDb().update(devices).set({ lastSeenAt: new Date() }).where(eq(devices.id, device.id));
  await deps.syncCheckRun(outcome.job.id);
  return outcome.job;
}

async function requireOwnJob(device: AgentDevice, jobId: number) {
  const [row] = await getDb()
    .select({ id: deploys.id, status: deploys.status, deviceId: deploys.deviceId, steps: deploys.steps })
    .from(deploys)
    .where(eq(deploys.id, jobId))
    .limit(1);
  if (!row || row.deviceId !== device.id) throw notFound("job");
  return row;
}

export type LogLineInput = { ts?: string; stream: "stdout" | "stderr" | "system"; line: string };

/** Append log lines. The agent masks secret values before sending them. */
export async function appendLogs(device: AgentDevice, jobId: number, lines: LogLineInput[]): Promise<number> {
  await requireOwnJob(device, jobId);
  if (lines.length === 0) return 0;
  const now = new Date();
  const values = lines.slice(0, MAX_LOG_LINES_PER_REQUEST).map((l) => {
    const ts = l.ts ? new Date(l.ts) : now;
    return {
      deployId: jobId,
      ts: Number.isNaN(ts.getTime()) ? now : ts,
      stream: l.stream,
      line: l.line.length > MAX_LOG_LINE_LENGTH ? l.line.slice(0, MAX_LOG_LINE_LENGTH) + "…" : l.line,
    };
  });
  await getDb().insert(deployLogs).values(values);
  return values.length;
}

export type JobUpdateInput = {
  status?: Exclude<DeployStatus, "queued">;
  steps?: DeployStep[];
  error?: string | null;
};

/**
 * Report progress on a claimed job. Only the claiming device may update it,
 * and only while it's running. Status and step changes update the check run.
 */
export async function updateJob(
  device: AgentDevice,
  jobId: number,
  input: JobUpdateInput,
  deps: Pick<ClaimDeps, "syncCheckRun"> = defaultDeps,
): Promise<{ status: DeployStatus }> {
  const current = await requireOwnJob(device, jobId);
  if (current.status !== "running") throw conflict(`job #${jobId} is already ${current.status}`);
  const status = input.status ?? current.status;
  const terminal = TERMINAL_STATUSES.includes(status);
  const [updated] = await getDb()
    .update(deploys)
    .set({
      status,
      ...(input.steps !== undefined ? { steps: input.steps } : {}),
      ...(input.error !== undefined ? { error: input.error?.slice(0, MAX_ERROR_LENGTH) ?? null } : {}),
      ...(terminal ? { finishedAt: new Date() } : {}),
    })
    .where(and(eq(deploys.id, jobId), eq(deploys.status, "running"), eq(deploys.deviceId, device.id)))
    .returning({ status: deploys.status });
  if (!updated) throw conflict(`job #${jobId} is no longer running`);
  if (status !== current.status || input.steps !== undefined) {
    await deps.syncCheckRun(jobId);
  }
  return { status: updated.status };
}
