import "server-only";
import { and, asc, desc, eq, gt, ne } from "drizzle-orm";
import type { HomelabConfig } from "../config/homelab-yml";
import { getDb } from "../db";
import { deployLogs, deploys, TERMINAL_STATUSES } from "../db/schema";
import { syncCheckRun } from "../github/checks";
import { canReadRepo } from "./access";
import { notFound } from "./errors";
import type { DeployLogsView, DeployTrigger, DeployView, Viewer } from "./types";
import { selectDeploys, toDeployView } from "./views";

export const LOG_PAGE_SIZE = 1000;

export type NewDeploy = {
  repoId: number;
  sha: string;
  ref: string;
  commitMessage: string | null;
  commitAuthor: string | null;
  trigger: DeployTrigger;
  triggeredBy: string | null;
  config: HomelabConfig;
};

/**
 * Queue a deploy and create its check run. `previousSha` is set to what's
 * running now (the latest successful deploy), so the agent can roll back to it.
 */
export async function createDeploy(input: NewDeploy): Promise<number> {
  const db = getDb();
  const current = await currentSuccessfulSha(input.repoId);
  const [row] = await db
    .insert(deploys)
    .values({
      repoId: input.repoId,
      sha: input.sha,
      ref: input.ref,
      commitMessage: input.commitMessage,
      commitAuthor: input.commitAuthor,
      trigger: input.trigger,
      triggeredBy: input.triggeredBy,
      config: input.config,
      target: input.config.target,
      previousSha: current,
      status: "queued",
    })
    .returning({ id: deploys.id });
  await syncCheckRun(row.id);
  return row.id;
}

/** The sha of the newest successful deploy of a repo: what's running now. */
export async function currentSuccessfulSha(repoId: number): Promise<string | null> {
  const [row] = await getDb()
    .select({ sha: deploys.sha })
    .from(deploys)
    .where(and(eq(deploys.repoId, repoId), eq(deploys.status, "succeeded")))
    .orderBy(desc(deploys.id))
    .limit(1);
  return row?.sha ?? null;
}

/** The newest successful sha other than `exclude`: the default rollback target. */
export async function previousSuccessfulSha(repoId: number, exclude: string | null): Promise<string | null> {
  const conditions = [eq(deploys.repoId, repoId), eq(deploys.status, "succeeded")];
  if (exclude) conditions.push(ne(deploys.sha, exclude));
  const [row] = await getDb()
    .select({ sha: deploys.sha })
    .from(deploys)
    .where(and(...conditions))
    .orderBy(desc(deploys.id))
    .limit(1);
  return row?.sha ?? null;
}

async function loadVisibleDeploy(viewer: Viewer, id: number) {
  const [row] = await selectDeploys(eq(deploys.id, id), 1);
  if (!row || !(await canReadRepo(viewer, row.repoId, row.repoInstallationId))) {
    throw notFound("deploy");
  }
  return row;
}

/** A deploy with its steps. Requires read access to the repo. */
export async function getDeploy(viewer: Viewer, id: number): Promise<DeployView> {
  return toDeployView(await loadVisibleDeploy(viewer, id));
}

/**
 * Log lines after `after` (a log line id), oldest first, up to 1000. Poll with
 * the returned `nextAfter` until `done`.
 */
export async function getDeployLogs(viewer: Viewer, id: number, after = 0): Promise<DeployLogsView> {
  const deploy = await loadVisibleDeploy(viewer, id);
  const rows = await getDb()
    .select({ id: deployLogs.id, ts: deployLogs.ts, stream: deployLogs.stream, line: deployLogs.line })
    .from(deployLogs)
    .where(and(eq(deployLogs.deployId, id), gt(deployLogs.id, after)))
    .orderBy(asc(deployLogs.id))
    .limit(LOG_PAGE_SIZE);
  const lines = rows.map((r) => ({ id: r.id, ts: r.ts.toISOString(), stream: r.stream, line: r.line }));
  const finished = TERMINAL_STATUSES.includes(deploy.status);
  return {
    lines,
    nextAfter: lines.length ? lines[lines.length - 1].id : after,
    done: finished && lines.length < LOG_PAGE_SIZE,
  };
}
