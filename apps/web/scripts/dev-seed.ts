/**
 * Dev-only seed for an end-to-end smoke of `hl agent run` against a local
 * control plane, without GitHub. Run with `pnpm db:seed-dev`.
 *
 * Inserts a fake installation, a repo (service) with a docker `.homelab.yml`,
 * a device with a fresh agent token, and one queued deploy targeting that
 * device. Prints the token and a ready-made agent config. Re-running adds a
 * new device token and a new queued deploy; the fake rows are reused.
 *
 * Refuses to run unless DATABASE_URL points at localhost.
 */
import { and, eq } from "drizzle-orm";
import { parseHomelabYml } from "../src/server/config/homelab-yml";
import { closeDb, getDb } from "../src/server/db";
import { deploys, devices, installations, repos } from "../src/server/db/schema";
import { generateAgentToken, hashAgentToken } from "../src/server/services/agent-token";

// Obviously fake ids, far from real GitHub ids.
const INSTALLATION_ID = 900_000_001;
const REPO_ID = 900_000_101;
const ACCOUNT = "dev-seed";
const REPO = `${ACCOUNT}/hello-docker`;
const DEVICE_NAME = process.env.SEED_DEVICE_NAME ?? "dev-device";
const LABELS = ["linux", "dev"];

function requireLocalDatabase(): string {
  const raw = process.env.DATABASE_URL;
  if (!raw) throw new Error("DATABASE_URL is not set");
  const host = new URL(raw).hostname;
  if (!["localhost", "127.0.0.1", "::1", "[::1]"].includes(host)) {
    throw new Error(`refusing to seed: DATABASE_URL host is "${host}", not localhost`);
  }
  return raw;
}

async function main() {
  requireLocalDatabase();
  const db = getDb();

  const parsed = parseHomelabYml(`template: docker\ntarget: ${DEVICE_NAME}\nports: ["8080:8080"]\n`);
  if (!parsed.ok) throw new Error(`seed config is invalid: ${JSON.stringify(parsed.errors)}`);
  const config = parsed.config;

  await db
    .insert(installations)
    .values({ id: INSTALLATION_ID, accountLogin: ACCOUNT, accountType: "User" })
    .onConflictDoNothing();
  await db
    .insert(repos)
    .values({ id: REPO_ID, installationId: INSTALLATION_ID, fullName: REPO, private: false, config })
    .onConflictDoUpdate({ target: repos.id, set: { config, updatedAt: new Date() } });

  const agentToken = generateAgentToken();
  const [existing] = await db
    .select({ id: devices.id })
    .from(devices)
    .where(and(eq(devices.installationId, INSTALLATION_ID), eq(devices.name, DEVICE_NAME)))
    .limit(1);
  let deviceId: string;
  if (existing) {
    await db.update(devices).set({ tokenHash: hashAgentToken(agentToken), labels: LABELS }).where(eq(devices.id, existing.id));
    deviceId = existing.id;
  } else {
    const [row] = await db
      .insert(devices)
      .values({ installationId: INSTALLATION_ID, name: DEVICE_NAME, labels: LABELS, tokenHash: hashAgentToken(agentToken) })
      .returning({ id: devices.id });
    deviceId = row.id;
  }

  // A made-up sha: the clone is expected to fail without a real repo.
  const sha = "0123456789abcdef0123456789abcdef01234567";
  // Inserted directly rather than through createDeploy(), which would also
  // try to create a GitHub check run (no App credentials here).
  const [deploy] = await db
    .insert(deploys)
    .values({
      repoId: REPO_ID,
      sha,
      ref: "refs/heads/main",
      commitMessage: "dev-seed: smoke deploy",
      commitAuthor: "dev-seed",
      trigger: "push",
      config,
      target: config.target,
      status: "queued",
    })
    .returning({ id: deploys.id });
  const deployId = deploy.id;

  const agentConfig = {
    server: "http://host.docker.internal:3105",
    agent: { deviceId, name: DEVICE_NAME, labels: LABELS, installationId: INSTALLATION_ID, agentToken },
  };
  console.log(`installation ${INSTALLATION_ID} (${ACCOUNT}), repo ${REPO}`);
  console.log(`device ${DEVICE_NAME} ${deviceId}`);
  console.log(`queued deploy #${deployId}`);
  console.log(`agent token: ${agentToken}`);
  console.log(`agent config (adjust server):\n${JSON.stringify(agentConfig, null, 2)}`);
}

main()
  .catch((err) => {
    console.error(err instanceof Error ? err.message : err);
    process.exitCode = 1;
  })
  .finally(() => closeDb());
