import "server-only";
import { eq, inArray, sql } from "drizzle-orm";
import { formatConfigErrors, parseHomelabYml } from "../config/homelab-yml";
import { getDb } from "../db";
import { installations, repos } from "../db/schema";
import { isAccountAllowed } from "../env";
import { createDeploy } from "../services/deploys";
import { fetchHomelabYml } from "./app";
import { createConfigErrorCheckRun } from "./checks";
import { invalidateUserAccess } from "./user-access";

type Account = { login: string; type: string };
type RepoRef = { id: number; full_name: string; private: boolean };

export type InstallationEvent = {
  action: string;
  installation: { id: number; account: Account | null };
  repositories?: RepoRef[];
};

export type InstallationRepositoriesEvent = {
  action: "added" | "removed" | string;
  installation: { id: number; account: Account | null };
  repositories_added?: RepoRef[];
  repositories_removed?: RepoRef[];
};

export type PushEvent = {
  ref: string;
  before: string;
  after: string;
  deleted?: boolean;
  installation?: { id: number };
  repository: RepoRef & { default_branch: string; owner: Account & { name?: string | null } };
  head_commit?: {
    id: string;
    message: string;
    author?: { name?: string; username?: string };
  } | null;
};

export type WebhookResult = { handled: boolean; detail: string; deployId?: number };

const accountType = (t: string | undefined): "User" | "Organization" => (t === "Organization" ? "Organization" : "User");

async function upsertInstallation(id: number, account: Account) {
  await getDb()
    .insert(installations)
    .values({ id, accountLogin: account.login, accountType: accountType(account.type) })
    .onConflictDoUpdate({
      target: installations.id,
      set: { accountLogin: account.login, accountType: accountType(account.type) },
    });
}

async function upsertRepos(installationId: number, list: RepoRef[], defaultBranch?: string) {
  if (list.length === 0) return;
  await getDb()
    .insert(repos)
    .values(
      list.map((r) => ({
        id: r.id,
        installationId,
        fullName: r.full_name,
        private: r.private,
        ...(defaultBranch ? { defaultBranch } : {}),
      })),
    )
    .onConflictDoUpdate({
      target: repos.id,
      set: {
        installationId: sql`excluded.installation_id`,
        fullName: sql`excluded.full_name`,
        private: sql`excluded.private`,
        ...(defaultBranch ? { defaultBranch: sql`excluded.default_branch` } : {}),
        updatedAt: sql`now()`,
      },
    });
}

export async function handleInstallation(e: InstallationEvent): Promise<WebhookResult> {
  const { id, account } = e.installation;
  if (!account) return { handled: false, detail: "installation has no account" };
  if (!isAccountAllowed(account.login)) return { handled: false, detail: `account ${account.login} is not allowed` };
  const db = getDb();
  switch (e.action) {
    case "created":
      await upsertInstallation(id, account);
      await upsertRepos(id, e.repositories ?? []);
      break;
    case "deleted":
      await db.delete(installations).where(eq(installations.id, id));
      break;
    case "suspend":
      await upsertInstallation(id, account);
      await db.update(installations).set({ suspendedAt: new Date() }).where(eq(installations.id, id));
      break;
    case "unsuspend":
      await upsertInstallation(id, account);
      await db.update(installations).set({ suspendedAt: null }).where(eq(installations.id, id));
      break;
    default:
      return { handled: false, detail: `installation.${e.action} ignored` };
  }
  invalidateUserAccess();
  return { handled: true, detail: `installation.${e.action}` };
}

export async function handleInstallationRepositories(e: InstallationRepositoriesEvent): Promise<WebhookResult> {
  const { id, account } = e.installation;
  if (!account) return { handled: false, detail: "installation has no account" };
  if (!isAccountAllowed(account.login)) return { handled: false, detail: `account ${account.login} is not allowed` };
  await upsertInstallation(id, account);
  await upsertRepos(id, e.repositories_added ?? []);
  const removed = (e.repositories_removed ?? []).map((r) => r.id);
  if (removed.length) await getDb().delete(repos).where(inArray(repos.id, removed));
  invalidateUserAccess();
  return { handled: true, detail: `installation_repositories.${e.action}` };
}

/**
 * A push to the repo's default branch with a valid `.homelab.yml` at that
 * sha queues a deploy. An invalid file gets a failed check run explaining
 * why. Every other ref, and repos without the file, are ignored.
 */
export async function handlePush(e: PushEvent): Promise<WebhookResult> {
  const installationId = e.installation?.id;
  if (!installationId) return { handled: false, detail: "push without installation" };
  const repo = e.repository;
  if (!isAccountAllowed(repo.owner.login)) return { handled: false, detail: `account ${repo.owner.login} is not allowed` };
  if (e.deleted || /^0+$/.test(e.after)) return { handled: false, detail: "branch deleted" };
  if (e.ref !== `refs/heads/${repo.default_branch}`) return { handled: false, detail: `ref ${e.ref} ignored` };

  const db = getDb();
  const [inst] = await db.select().from(installations).where(eq(installations.id, installationId)).limit(1);
  if (inst?.suspendedAt) return { handled: false, detail: "installation suspended" };
  if (!inst) {
    await upsertInstallation(installationId, { login: repo.owner.login, type: repo.owner.type });
  }
  await upsertRepos(installationId, [repo], repo.default_branch);

  const text = await fetchHomelabYml(installationId, repo.full_name, e.after);
  if (text === null) {
    await db.update(repos).set({ config: null, updatedAt: new Date() }).where(eq(repos.id, repo.id));
    return { handled: false, detail: "no .homelab.yml" };
  }
  const parsed = parseHomelabYml(text);
  if (!parsed.ok) {
    await createConfigErrorCheckRun(installationId, repo.full_name, e.after, formatConfigErrors(parsed.errors));
    return { handled: true, detail: "invalid .homelab.yml" };
  }
  await db.update(repos).set({ config: parsed.config, updatedAt: new Date() }).where(eq(repos.id, repo.id));

  const author = e.head_commit?.author;
  const deployId = await createDeploy({
    repoId: repo.id,
    sha: e.after,
    ref: e.ref,
    commitMessage: e.head_commit?.message ?? null,
    commitAuthor: author?.username ?? author?.name ?? null,
    trigger: "push",
    triggeredBy: null,
    config: parsed.config,
  });
  return { handled: true, detail: "deploy queued", deployId };
}

/** Dispatch a verified webhook delivery by its `X-GitHub-Event` name. */
export async function handleWebhookEvent(event: string, payload: unknown): Promise<WebhookResult> {
  switch (event) {
    case "installation":
      return handleInstallation(payload as InstallationEvent);
    case "installation_repositories":
      return handleInstallationRepositories(payload as InstallationRepositoriesEvent);
    case "push":
      return handlePush(payload as PushEvent);
    case "ping":
      return { handled: true, detail: "pong" };
    default:
      return { handled: false, detail: `event ${event} ignored` };
  }
}
