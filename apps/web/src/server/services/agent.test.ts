/**
 * Job claim against a real Postgres. Set TEST_DATABASE_URL to run, e.g.
 *   docker run -d --name hlci-test-pg -p 55432:5432 -e POSTGRES_PASSWORD=dev postgres:17
 *   TEST_DATABASE_URL=postgres://postgres:dev@localhost:55432/postgres pnpm test
 * The test drops and recreates the public schema, so never point it at real data.
 */
import { resolve } from "node:path";
import { sql } from "drizzle-orm";
import { migrate } from "drizzle-orm/postgres-js/migrator";
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { closeDb, setDatabaseUrl, type Database } from "../db";
import { deployLogs, deploys, devices, installations, repos } from "../db/schema";
import type { HomelabConfig } from "../config/homelab-yml";
import { claimJob, updateJob, type AgentDevice, type ClaimDeps } from "./agent";

const url = process.env.TEST_DATABASE_URL;

const config: HomelabConfig = { template: "docker", target: "mini" };

function deps(overrides: Partial<ClaimDeps> = {}): ClaimDeps {
  return {
    mintToken: vi.fn(async () => ({ token: "ghs_test", expiresAt: "2030-01-01T00:00:00.000Z" })),
    syncCheckRun: vi.fn(async () => {}),
    ...overrides,
  };
}

describe.skipIf(!url)("claimJob (Postgres)", () => {
  let db: Database;
  let seq = 0;

  beforeAll(async () => {
    db = setDatabaseUrl(url!);
    await db.execute(sql`DROP SCHEMA IF EXISTS public CASCADE`);
    await db.execute(sql`DROP SCHEMA IF EXISTS drizzle CASCADE`);
    await db.execute(sql`CREATE SCHEMA public`);
    await migrate(db, { migrationsFolder: resolve(import.meta.dirname, "../../../drizzle") });
  });

  afterAll(async () => {
    await closeDb();
  });

  beforeEach(async () => {
    await db.execute(sql`TRUNCATE deploy_logs, deploys, devices, repos, installations RESTART IDENTITY CASCADE`);
    await db.insert(installations).values([
      { id: 1, accountLogin: "octo", accountType: "User" },
      { id: 2, accountLogin: "other-org", accountType: "Organization" },
    ]);
    await db.insert(repos).values([
      { id: 101, installationId: 1, fullName: "octo/alpha" },
      { id: 102, installationId: 1, fullName: "octo/beta" },
      { id: 103, installationId: 1, fullName: "octo/gamma" },
      { id: 201, installationId: 2, fullName: "other-org/delta" },
    ]);
  });

  async function device(installationId: number, name: string, labels: string[] = []): Promise<AgentDevice> {
    const [row] = await db
      .insert(devices)
      .values({ installationId, name, labels, tokenHash: `hash-${++seq}` })
      .returning({ id: devices.id });
    return { id: row.id, installationId, name, labels };
  }

  async function queue(repoId: number, target: string): Promise<number> {
    const [row] = await db
      .insert(deploys)
      .values({ repoId, sha: `${++seq}`.padStart(40, "a"), ref: "refs/heads/main", trigger: "push", config, target })
      .returning({ id: deploys.id });
    return row.id;
  }

  async function statusOf(id: number) {
    const [row] = await db.select().from(deploys).where(sql`${deploys.id} = ${id}`);
    return row;
  }

  it("claims a deploy whose target is the device name, with a scoped clone token", async () => {
    const mini = await device(1, "mini");
    const id = await queue(101, "mini");
    const d = deps();

    const job = await claimJob(mini, d);

    expect(job).toMatchObject({ id, repo: "octo/alpha", cloneToken: "ghs_test", config });
    expect(d.mintToken).toHaveBeenCalledWith(1, "alpha");
    expect(d.syncCheckRun).toHaveBeenCalledWith(id);
    const row = await statusOf(id);
    expect(row.status).toBe("running");
    expect(row.deviceId).toBe(mini.id);
    expect(row.startedAt).not.toBeNull();
  });

  it("matches on labels, and ignores deploys for other targets", async () => {
    const box = await device(1, "box", ["linux", "gpu"]);
    await queue(101, "mini");
    const id = await queue(102, "gpu");

    expect((await claimJob(box, deps()))?.id).toBe(id);
    expect(await claimJob(box, deps())).toBeNull();
  });

  it("never claims across installations", async () => {
    const theirs = await device(2, "mini");
    await queue(101, "mini");

    expect(await claimJob(theirs, deps())).toBeNull();
  });

  it("skips suspended installations", async () => {
    const mini = await device(1, "mini");
    await queue(101, "mini");
    await db.update(installations).set({ suspendedAt: new Date() }).where(sql`${installations.id} = 1`);

    expect(await claimJob(mini, deps())).toBeNull();
  });

  it("runs one deploy per repo at a time, oldest first", async () => {
    const a = await device(1, "a", ["mini"]);
    const b = await device(1, "b", ["mini"]);
    const first = await queue(101, "mini");
    const second = await queue(101, "mini");

    expect((await claimJob(a, deps()))?.id).toBe(first);
    expect(await claimJob(b, deps())).toBeNull();

    await updateJob(a, first, { status: "succeeded" }, deps());
    expect((await statusOf(first)).finishedAt).not.toBeNull();
    expect((await claimJob(b, deps()))?.id).toBe(second);
  });

  it("hands out distinct jobs to concurrent claimers (SKIP LOCKED)", async () => {
    const ids = [await queue(101, "mini"), await queue(102, "mini"), await queue(103, "mini")];
    const agents = await Promise.all(["a", "b", "c", "d", "e"].map((n) => device(1, n, ["mini"])));

    const jobs = await Promise.all(agents.map((agent) => claimJob(agent, deps())));
    const claimed = jobs.filter((j) => j !== null).map((j) => j.id);

    expect(new Set(claimed).size).toBe(claimed.length);
    expect(claimed.sort((x, y) => x - y)).toEqual(ids);
  });

  it("concurrent claims for one repo start only one deploy", async () => {
    await queue(101, "mini");
    await queue(101, "mini");
    const agents = await Promise.all(["a", "b", "c"].map((n) => device(1, n, ["mini"])));

    const jobs = await Promise.all(agents.map((agent) => claimJob(agent, deps())));

    expect(jobs.filter((j) => j !== null)).toHaveLength(1);
    const running = await db.select().from(deploys).where(sql`${deploys.status} = 'running'`);
    expect(running).toHaveLength(1);
  });

  it("rolls the claim back when GitHub is briefly unavailable", async () => {
    const mini = await device(1, "mini");
    const id = await queue(101, "mini");
    const outage = Object.assign(new Error("Service Unavailable"), { status: 503 });
    const failing = deps({ mintToken: vi.fn(async () => Promise.reject(outage)) });

    await expect(claimJob(mini, failing)).rejects.toThrow("Service Unavailable");

    const row = await statusOf(id);
    expect(row.status).toBe("queued");
    expect(row.deviceId).toBeNull();
    expect((await claimJob(mini, deps()))?.id).toBe(id);
  });

  it("fails the deploy when a clone token can't be minted, and moves on to the next", async () => {
    const mini = await device(1, "mini");
    const first = await queue(101, "mini");
    const second = await queue(102, "mini");
    const d = deps({ mintToken: vi.fn(async () => Promise.reject(new Error("Missing required environment variable GITHUB_APP_ID"))) });

    expect(await claimJob(mini, d)).toBeNull();

    const row = await statusOf(first);
    expect(row.status).toBe("failed");
    expect(row.finishedAt).not.toBeNull();
    expect(row.error).toContain("could not get a clone token");
    expect(row.error).toContain("GITHUB_APP_ID");
    const logs = await db.select().from(deployLogs).where(sql`${deployLogs.deployId} = ${first}`);
    expect(logs).toHaveLength(1);
    expect(logs[0].stream).toBe("system");
    expect(d.syncCheckRun).toHaveBeenCalledWith(first);

    expect((await claimJob(mini, deps()))?.id).toBe(second);
  });
});
