/**
 * Agent token helpers. Free of `server-only` and other server imports so dev
 * scripts (scripts/dev-seed.ts) can use them; re-exported from devices.ts.
 */
import { createHash, randomBytes } from "node:crypto";

export const AGENT_TOKEN_PREFIX = "hlagent_";

/** `hlagent_` + 32 random bytes (base64url). */
export function generateAgentToken(): string {
  return AGENT_TOKEN_PREFIX + randomBytes(32).toString("base64url");
}

export function hashAgentToken(token: string): string {
  return createHash("sha256").update(token, "utf8").digest("hex");
}
