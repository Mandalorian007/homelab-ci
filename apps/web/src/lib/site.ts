import pkg from "../../package.json"

/**
 * Static, non-secret settings for the UI. Self-hosters can override the
 * public values with NEXT_PUBLIC_* env vars at build time.
 */
const appSlug = process.env.NEXT_PUBLIC_GITHUB_APP_SLUG ?? "homelab-ci"

export const siteConfig = {
  name: "homelab-ci",
  description: "Merge to main, and the right device deploys it.",
  version: pkg.version,
  repoUrl:
    process.env.NEXT_PUBLIC_REPO_URL ??
    "https://github.com/Mandalorian007/homelab-ci",
  apiSpecUrl: "/api/v1/openapi.json",
  docsUrl: "/docs",
  /** The GitHub App's install / manage-installations page. */
  installUrl: `https://github.com/apps/${appSlug}/installations/new`,
} as const
