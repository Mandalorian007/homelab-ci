import "server-only";
import { App } from "@octokit/app";
import { githubPrivateKey, optionalEnv, requireEnv } from "../env";

type GitHubApp = App;

const globalForApp = globalThis as unknown as { __homelabGitHubApp?: GitHubApp };

/** The GitHub App client, created on first use from the GITHUB_APP_* env vars. */
export function getGitHubApp(): GitHubApp {
  if (!globalForApp.__homelabGitHubApp) {
    const clientId = optionalEnv("GITHUB_APP_CLIENT_ID");
    const clientSecret = optionalEnv("GITHUB_APP_CLIENT_SECRET");
    globalForApp.__homelabGitHubApp = new App({
      appId: requireEnv("GITHUB_APP_ID"),
      privateKey: githubPrivateKey(),
      ...(clientId && clientSecret ? { oauth: { clientId, clientSecret } } : {}),
    });
  }
  return globalForApp.__homelabGitHubApp;
}

/** An Octokit authenticated as one installation. */
export async function installationOctokit(installationId: number) {
  return getGitHubApp().getInstallationOctokit(installationId);
}

/**
 * Mint a short-lived (1 hour, GitHub's fixed lifetime) installation token
 * scoped to a single repository with `contents: read`. Used by agents to clone.
 */
export async function mintRepoReadToken(
  installationId: number,
  repoName: string,
): Promise<{ token: string; expiresAt: string }> {
  const res = await getGitHubApp().octokit.request(
    "POST /app/installations/{installation_id}/access_tokens",
    {
      installation_id: installationId,
      repositories: [repoName],
      permissions: { contents: "read" },
    },
  );
  return { token: res.data.token, expiresAt: res.data.expires_at };
}

/**
 * Read `.homelab.yml` at a commit. Returns null when the file doesn't exist.
 */
export async function fetchHomelabYml(
  installationId: number,
  fullName: string,
  sha: string,
): Promise<string | null> {
  const [owner, repo] = fullName.split("/");
  const octokit = await installationOctokit(installationId);
  try {
    const res = await octokit.request("GET /repos/{owner}/{repo}/contents/{path}", {
      owner,
      repo,
      path: ".homelab.yml",
      ref: sha,
      mediaType: { format: "raw" },
    });
    return typeof res.data === "string" ? res.data : String(res.data);
  } catch (err) {
    if (isNotFound(err)) return null;
    throw err;
  }
}

export function isNotFound(err: unknown): boolean {
  return typeof err === "object" && err !== null && "status" in err && (err as { status: number }).status === 404;
}
