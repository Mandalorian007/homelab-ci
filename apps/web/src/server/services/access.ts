import "server-only";
import { eq, sql } from "drizzle-orm";
import { getDb } from "../db";
import { repos } from "../db/schema";
import { getUserAccess, type RepoAccess } from "../github/user-access";
import { forbidden, notFound } from "./errors";
import type { Viewer } from "./types";

export type RepoRow = typeof repos.$inferSelect;

/**
 * Load a repo the viewer can read, by `owner/name` (case-insensitive).
 * Repos the viewer can't see are reported as not found, so their existence
 * doesn't leak.
 */
export async function requireRepoAccess(
  viewer: Viewer,
  fullName: string,
): Promise<{ repo: RepoRow; access: RepoAccess }> {
  const [repo] = await getDb()
    .select()
    .from(repos)
    .where(eq(sql`lower(${repos.fullName})`, fullName.toLowerCase()))
    .limit(1);
  if (!repo) throw notFound("service");
  const access = (await getUserAccess(viewer.id)).repos.get(repo.id);
  if (!access || access.installationId !== repo.installationId) throw notFound("service");
  return { repo, access };
}

export function requirePush(access: RepoAccess): void {
  if (!access.push) throw forbidden("you need push permission on this repo to deploy it");
}

export async function canReadRepo(viewer: Viewer, repoId: number, installationId: number): Promise<RepoAccess | null> {
  const access = (await getUserAccess(viewer.id)).repos.get(repoId);
  return access && access.installationId === installationId ? access : null;
}
