import "server-only";
import { and, desc, eq, inArray, isNotNull, like } from "drizzle-orm";
import { getDb } from "../db";
import { deploys, repos } from "../db/schema";
import { getUserAccess } from "../github/user-access";
import { requirePush, requireRepoAccess, type RepoRow } from "./access";
import { createDeploy, currentSuccessfulSha, previousSuccessfulSha } from "./deploys";
import { badRequest, conflict, notFound } from "./errors";
import type { DeployView, ServiceDetailView, ServiceState, ServiceView, Viewer } from "./types";
import { deployViewsByIds, selectDeploys, toDeployView } from "./views";

const RECENT_DEPLOYS = 25;

function stateOf(latest: DeployView | null): ServiceState {
  if (!latest) return "never_deployed";
  switch (latest.status) {
    case "queued":
    case "running":
      return "deploying";
    case "succeeded":
      return "healthy";
    default:
      return latest.status;
  }
}

function toServiceView(
  repo: RepoRow & { config: NonNullable<RepoRow["config"]> },
  latest: DeployView | null,
  current: DeployView | null,
  canDeploy: boolean,
): ServiceView {
  const [owner, name] = repo.fullName.split("/");
  return {
    id: repo.id,
    fullName: repo.fullName,
    owner,
    name,
    installationId: repo.installationId,
    private: repo.private,
    defaultBranch: repo.defaultBranch,
    template: repo.config.template,
    target: repo.config.target,
    config: repo.config,
    state: stateOf(latest),
    latestDeploy: latest,
    currentDeploy: current,
    canDeploy,
  };
}

function hasConfig(repo: RepoRow): repo is RepoRow & { config: NonNullable<RepoRow["config"]> } {
  return repo.config !== null;
}

async function latestDeployIds(repoIds: number[], onlySucceeded: boolean): Promise<Map<number, number>> {
  if (repoIds.length === 0) return new Map();
  const where = onlySucceeded
    ? and(inArray(deploys.repoId, repoIds), eq(deploys.status, "succeeded"))
    : inArray(deploys.repoId, repoIds);
  const rows = await getDb()
    .selectDistinctOn([deploys.repoId], { repoId: deploys.repoId, id: deploys.id })
    .from(deploys)
    .where(where)
    .orderBy(deploys.repoId, desc(deploys.id));
  return new Map(rows.map((r) => [r.repoId, r.id]));
}

/** Enabled repos (with a `.homelab.yml`) the viewer can read, each with its latest deploy. */
export async function listServices(viewer: Viewer): Promise<ServiceView[]> {
  const access = await getUserAccess(viewer.id);
  const ids = [...access.repos.keys()];
  if (ids.length === 0) return [];
  const rows = (
    await getDb()
      .select()
      .from(repos)
      .where(and(inArray(repos.id, ids), isNotNull(repos.config)))
      .orderBy(repos.fullName)
  )
    .filter(hasConfig)
    .filter((r) => access.repos.get(r.id)?.installationId === r.installationId);
  const repoIds = rows.map((r) => r.id);
  const [latestIds, currentIds] = await Promise.all([
    latestDeployIds(repoIds, false),
    latestDeployIds(repoIds, true),
  ]);
  const views = await deployViewsByIds([...new Set([...latestIds.values(), ...currentIds.values()])]);
  return rows.map((r) =>
    toServiceView(
      r,
      views.get(latestIds.get(r.id) ?? -1) ?? null,
      views.get(currentIds.get(r.id) ?? -1) ?? null,
      access.repos.get(r.id)?.push ?? false,
    ),
  );
}

/** One service with its recent deploys. */
export async function getService(viewer: Viewer, owner: string, name: string): Promise<ServiceDetailView> {
  const { repo, access } = await requireRepoAccess(viewer, `${owner}/${name}`);
  if (!hasConfig(repo)) throw notFound("service");
  const rows = await selectDeploys(eq(deploys.repoId, repo.id), RECENT_DEPLOYS);
  const recent = rows.map(toDeployView);
  let currentView = recent.find((d) => d.status === "succeeded") ?? null;
  if (!currentView) {
    // The last success may be older than the recent page.
    const currentId = (await latestDeployIds([repo.id], true)).get(repo.id);
    currentView = currentId ? ((await deployViewsByIds([currentId])).get(currentId) ?? null) : null;
  }
  return {
    ...toServiceView(repo, recent[0] ?? null, currentView, access.push),
    deploys: recent,
    rollbackSha: await previousSuccessfulSha(repo.id, currentView?.sha ?? null),
  };
}

async function deployFrom(viewer: Viewer, sourceId: number, trigger: "redeploy" | "rollback"): Promise<DeployView> {
  const [source] = await selectDeploys(eq(deploys.id, sourceId), 1);
  const id = await createDeploy({
    repoId: source.repoId,
    sha: source.sha,
    ref: source.ref,
    commitMessage: source.commitMessage,
    commitAuthor: source.commitAuthor,
    trigger,
    triggeredBy: viewer.id,
    config: source.config,
  });
  const [row] = await selectDeploys(eq(deploys.id, id), 1);
  return toDeployView(row);
}

/**
 * Deploy the currently deployed sha again (for example, after rotating a
 * secret). If nothing has deployed successfully yet, retries the newest deploy.
 * Requires push permission.
 */
export async function redeployService(viewer: Viewer, owner: string, name: string): Promise<DeployView> {
  const { repo, access } = await requireRepoAccess(viewer, `${owner}/${name}`);
  if (!hasConfig(repo)) throw notFound("service");
  requirePush(access);
  const ids = await Promise.all([latestDeployIds([repo.id], true), latestDeployIds([repo.id], false)]);
  const sourceId = ids[0].get(repo.id) ?? ids[1].get(repo.id);
  if (!sourceId) throw conflict("nothing has been deployed yet; push to the default branch first");
  return deployFrom(viewer, sourceId, "redeploy");
}

const SHA_RE = /^[0-9a-f]{7,40}$/;

/**
 * Deploy an earlier successful sha. Without `sha`, rolls back to the previous
 * successful sha. `sha` may be abbreviated (7+ hex characters). Requires push
 * permission.
 */
export async function rollbackService(
  viewer: Viewer,
  owner: string,
  name: string,
  sha?: string,
): Promise<DeployView> {
  const { repo, access } = await requireRepoAccess(viewer, `${owner}/${name}`);
  if (!hasConfig(repo)) throw notFound("service");
  requirePush(access);
  let target: string | null;
  if (sha) {
    const wanted = sha.trim().toLowerCase();
    if (!SHA_RE.test(wanted)) throw badRequest("sha must be 7 to 40 hex characters");
    target = wanted;
  } else {
    target = await previousSuccessfulSha(repo.id, await currentSuccessfulSha(repo.id));
    if (!target) throw conflict("there is no earlier successful deploy to roll back to");
  }
  const matches = await getDb()
    .selectDistinctOn([deploys.sha], { id: deploys.id, sha: deploys.sha })
    .from(deploys)
    .where(and(eq(deploys.repoId, repo.id), eq(deploys.status, "succeeded"), like(deploys.sha, `${target}%`)))
    .orderBy(deploys.sha, desc(deploys.id))
    .limit(2);
  if (matches.length === 0) throw badRequest(`no successful deploy of ${target.slice(0, 7)} to roll back to`);
  if (matches.length > 1) throw badRequest(`${target} matches more than one sha; use more characters`);
  return deployFrom(viewer, matches[0].id, "rollback");
}
