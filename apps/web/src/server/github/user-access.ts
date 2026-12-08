import "server-only";
import { getGitHubAccessToken } from "../auth";
import { getDb } from "../db";
import { installations } from "../db/schema";
import { isAccountAllowed } from "../env";
import { ServiceError } from "../services/errors";

export type AccessibleInstallation = {
  id: number;
  accountLogin: string;
  accountType: "User" | "Organization";
};

export type RepoAccess = {
  id: number;
  fullName: string;
  installationId: number;
  /** Can redeploy and roll back. */
  push: boolean;
};

export type UserAccess = {
  installations: AccessibleInstallation[];
  repos: Map<number, RepoAccess>;
};

const TTL_MS = 60_000;
const cache = new Map<string, { expires: number; value: Promise<UserAccess> }>();

/**
 * What this user can reach, from GitHub's point of view: the App
 * installations they can access and the repos in each, with their push
 * permission. Uses the user's own GitHub token and is cached in memory for
 * about 60 seconds.
 */
export function getUserAccess(userId: string): Promise<UserAccess> {
  const now = Date.now();
  const hit = cache.get(userId);
  if (hit && hit.expires > now) return hit.value;
  const value = loadUserAccess(userId);
  cache.set(userId, { expires: now + TTL_MS, value });
  // Don't cache failures.
  value.catch(() => cache.delete(userId));
  if (cache.size > 1000) {
    for (const [key, entry] of cache) if (entry.expires <= now) cache.delete(key);
  }
  return value;
}

export function invalidateUserAccess(userId?: string): void {
  if (userId) {
    cache.delete(userId);
    for (const key of ownerCache.keys()) if (key.startsWith(`${userId}:`)) ownerCache.delete(key);
  } else {
    cache.clear();
    ownerCache.clear();
  }
}

/** Whether the viewer owns an installation, so may enroll and revoke its devices. */
export type InstallationOwnership = { owner: true } | { owner: false; reason: string };

/** A check that couldn't be completed. Reported as "not an owner", never cached. */
class Unverified extends Error {}

const ownerCache = new Map<string, { expires: number; value: Promise<InstallationOwnership> }>();

/**
 * Whether this user owns the installation, checked with their own GitHub
 * token:
 * - a User account: the user's GitHub login is the account login
 * - an Organization: the user is an active org admin
 *   (GET /user/memberships/orgs/{org}, which needs the App's
 *   "Members: read" organization permission)
 * Fails closed: anything that can't be verified counts as "not an owner".
 * Definite answers are cached like getUserAccess(), for about 60 s.
 */
export async function getInstallationOwnership(
  userId: string,
  installation: AccessibleInstallation,
): Promise<InstallationOwnership> {
  const key = `${userId}:${installation.id}`;
  const now = Date.now();
  const hit = ownerCache.get(key);
  let value: Promise<InstallationOwnership>;
  if (hit && hit.expires > now) {
    value = hit.value;
  } else {
    value = loadOwnership(userId, installation);
    ownerCache.set(key, { expires: now + TTL_MS, value });
    value.catch(() => ownerCache.delete(key));
    if (ownerCache.size > 1000) {
      for (const [k, entry] of ownerCache) if (entry.expires <= now) ownerCache.delete(k);
    }
  }
  try {
    return await value;
  } catch (err) {
    if (err instanceof Unverified) return { owner: false, reason: err.message };
    throw err;
  }
}

async function loadOwnership(userId: string, installation: AccessibleInstallation): Promise<InstallationOwnership> {
  const account = installation.accountLogin;
  const token = await getGitHubAccessToken(userId);
  if (!token) throw new Unverified("couldn't verify your GitHub identity; sign in again");

  if (installation.accountType === "User") {
    const me = await gh<{ login: string }>(token, "/user").catch(() => {
      throw new Unverified("couldn't verify your GitHub identity with GitHub; try again");
    });
    return me.login.toLowerCase() === account.toLowerCase()
      ? { owner: true }
      : { owner: false, reason: `only ${account} can manage devices in the ${account} installation` };
  }

  const membership = await gh<{ role?: string; state?: string }>(
    token,
    `/user/memberships/orgs/${encodeURIComponent(account)}`,
  ).catch(() => {
    throw new Unverified(
      `couldn't verify that you're an admin of the ${account} organization. Only org admins can manage its ` +
        `devices, and the GitHub App needs the "Members: read" organization permission to check`,
    );
  });
  return membership.role === "admin" && membership.state === "active"
    ? { owner: true }
    : { owner: false, reason: `only admins of the ${account} organization can manage its devices` };
}

type GhInstallation = {
  id: number;
  account: { login: string; type: string } | null;
  suspended_at: string | null;
};
type GhRepo = { id: number; full_name: string; permissions?: { push?: boolean; admin?: boolean; maintain?: boolean } };

async function gh<T>(token: string, path: string): Promise<T> {
  const res = await fetch(`https://api.github.com${path}`, {
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: `Bearer ${token}`,
      "X-GitHub-Api-Version": "2022-11-28",
      "User-Agent": "homelab-ci",
    },
    cache: "no-store",
  });
  // A 401 here means the user's GitHub token was revoked or expired: that's
  // "sign in again", not a server error.
  if (res.status === 401) throw new ServiceError("unauthorized", "GitHub no longer accepts your sign-in; sign in again (hl login)");
  if (!res.ok) throw new Error(`GitHub ${path} returned ${res.status}`);
  return (await res.json()) as T;
}

async function paginate<T>(token: string, path: string, key: string): Promise<T[]> {
  const out: T[] = [];
  for (let page = 1; page <= 50; page++) {
    const sep = path.includes("?") ? "&" : "?";
    const data = await gh<Record<string, T[]>>(token, `${path}${sep}per_page=100&page=${page}`);
    const items = data[key] ?? [];
    out.push(...items);
    if (items.length < 100) break;
  }
  return out;
}

async function loadUserAccess(userId: string): Promise<UserAccess> {
  const token = await getGitHubAccessToken(userId);
  if (!token) return { installations: [], repos: new Map() };

  const ghInstallations = await paginate<GhInstallation>(token, "/user/installations", "installations");
  const accessible: AccessibleInstallation[] = ghInstallations
    .filter((i) => i.account && !i.suspended_at && isAccountAllowed(i.account.login))
    .map((i) => ({
      id: i.id,
      accountLogin: i.account!.login,
      accountType: i.account!.type === "Organization" ? "Organization" : "User",
    }));

  // Make sure every installation the user can see exists locally, in case a
  // webhook was missed. Devices need the row to exist.
  if (accessible.length > 0) {
    await getDb()
      .insert(installations)
      .values(accessible.map((i) => ({ id: i.id, accountLogin: i.accountLogin, accountType: i.accountType })))
      .onConflictDoNothing();
  }

  const repos = new Map<number, RepoAccess>();
  const lists = await Promise.all(
    accessible.map(async (inst) => ({
      inst,
      repos: await paginate<GhRepo>(token, `/user/installations/${inst.id}/repositories`, "repositories"),
    })),
  );
  for (const { inst, repos: list } of lists) {
    for (const r of list) {
      const p = r.permissions ?? {};
      repos.set(r.id, {
        id: r.id,
        fullName: r.full_name,
        installationId: inst.id,
        push: Boolean(p.push || p.maintain || p.admin),
      });
    }
  }
  return { installations: accessible, repos };
}
