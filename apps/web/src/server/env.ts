/**
 * Environment access. Values are read lazily so that `next build` and the
 * OpenAPI script work without a configured environment.
 */

export type EnvKey =
  | "BETTER_AUTH_SECRET"
  | "BETTER_AUTH_URL"
  | "DATABASE_URL"
  | "GITHUB_APP_ID"
  | "GITHUB_APP_PRIVATE_KEY"
  | "GITHUB_APP_CLIENT_ID"
  | "GITHUB_APP_CLIENT_SECRET"
  | "GITHUB_WEBHOOK_SECRET"
  | "GITHUB_APP_SLUG"
  | "HOMELAB_ALLOWED_ACCOUNTS";

export function optionalEnv(key: EnvKey): string | undefined {
  const value = process.env[key];
  return value === undefined || value === "" ? undefined : value;
}

export function requireEnv(key: EnvKey): string {
  const value = optionalEnv(key);
  if (value === undefined) {
    throw new Error(`Missing required environment variable ${key}`);
  }
  return value;
}

/** Public base URL of this control plane, without a trailing slash. */
export function baseUrl(): string {
  return (optionalEnv("BETTER_AUTH_URL") ?? "http://localhost:3000").replace(/\/+$/, "");
}

/**
 * The operator allowlist (HOMELAB_ALLOWED_ACCOUNTS). Returns null when unset,
 * meaning every installation is served.
 */
export function allowedAccounts(): Set<string> | null {
  const raw = optionalEnv("HOMELAB_ALLOWED_ACCOUNTS");
  if (!raw) return null;
  const set = new Set(
    raw
      .split(",")
      .map((s) => s.trim().toLowerCase())
      .filter(Boolean),
  );
  return set.size ? set : null;
}

export function isAccountAllowed(login: string): boolean {
  const allowed = allowedAccounts();
  return allowed === null || allowed.has(login.toLowerCase());
}

/** GitHub shows PEM keys with real newlines; env files often carry "\n". */
export function githubPrivateKey(): string {
  return requireEnv("GITHUB_APP_PRIVATE_KEY").replace(/\\n/g, "\n");
}

/** The GitHub App's public install page, or null when the slug is unset. */
export function githubAppInstallUrl(): string | null {
  const slug = optionalEnv("GITHUB_APP_SLUG");
  return slug ? `https://github.com/apps/${slug}/installations/new` : null;
}
