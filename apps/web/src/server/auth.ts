import { betterAuth } from "better-auth";
import { drizzleAdapter } from "better-auth/adapters/drizzle";
import { bearer } from "better-auth/plugins/bearer";
import { deviceAuthorization } from "better-auth/plugins/device-authorization";
import { and, eq } from "drizzle-orm";
import { db, getDb } from "./db";
import * as schema from "./db/schema";
import { baseUrl, optionalEnv } from "./env";

/**
 * Better Auth. GitHub is the only sign-in method, using the GitHub App's own
 * OAuth client, so the stored user token can read the user's repo
 * permissions. `bearer` lets the CLI send the session token; the device
 * authorization plugin powers `hl login`.
 */
export const auth = betterAuth({
  appName: "homelab-ci",
  baseURL: baseUrl(),
  secret: optionalEnv("BETTER_AUTH_SECRET"),
  database: drizzleAdapter(db, { provider: "pg", schema }),
  emailAndPassword: { enabled: false },
  socialProviders: {
    github: {
      clientId: optionalEnv("GITHUB_APP_CLIENT_ID") ?? "",
      clientSecret: optionalEnv("GITHUB_APP_CLIENT_SECRET") ?? "",
      mapProfileToUser: (profile) => ({
        githubLogin: profile.login,
        // The App may not have the "Email addresses" permission. Fall back to
        // the noreply address so sign-in still works.
        ...(profile.email ? {} : { email: `${profile.id}+${profile.login}@users.noreply.github.com` }),
      }),
    },
  },
  user: {
    additionalFields: {
      githubLogin: { type: "string", required: false, input: false },
    },
  },
  account: {
    // Keep the GitHub token fresh on every sign-in.
    updateAccountOnSignIn: true,
  },
  plugins: [
    bearer(),
    deviceAuthorization({
      verificationUri: "/device",
      expiresIn: "15m",
      interval: "5s",
    }),
  ],
});

export type Session = typeof auth.$Infer.Session;

/**
 * A valid GitHub user access token for this user, refreshed by Better Auth
 * when it's expired (GitHub App user tokens last 8 hours). Returns null when
 * the user has no linked GitHub account or the refresh fails.
 */
export async function getGitHubAccessToken(userId: string): Promise<string | null> {
  const [account] = await getDb()
    .select({ id: schema.account.id })
    .from(schema.account)
    .where(and(eq(schema.account.userId, userId), eq(schema.account.providerId, "github")))
    .limit(1);
  if (!account) return null;
  try {
    const tokens = await auth.api.getAccessToken({ body: { accountId: account.id, userId } });
    return tokens.accessToken ?? null;
  } catch {
    return null;
  }
}
