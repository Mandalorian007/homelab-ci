/**
 * Device enrollment rules against a real Postgres. Set TEST_DATABASE_URL to
 * run (see agent.test.ts). The test drops and recreates the public schema, so
 * never point it at real data.
 *
 * GitHub is mocked: getUserAccess() and getInstallationOwnership() are
 * stubbed per test. Their GitHub calls are covered in user-access.test.ts.
 */
import { resolve } from "node:path";
import { sql } from "drizzle-orm";
import { migrate } from "drizzle-orm/postgres-js/migrator";
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { closeDb, setDatabaseUrl, type Database } from "../db";
import { deploys, devices, installations, repos, user } from "../db/schema";
import type { AccessibleInstallation, InstallationOwnership } from "../github/user-access";
import { claimJob, heartbeat, type AgentDevice, type ClaimDeps } from "./agent";
import { createDevice, deleteDevice } from "./devices";

const gh = vi.hoisted(() => ({
  installations: [] as AccessibleInstallation[],
  ownership: vi.fn<(userId: string, inst: AccessibleInstallation) => Promise<InstallationOwnership>>(),
}));

vi.mock("../github/user-access", () => ({
  getUserAccess: vi.fn(async () => ({ installations: gh.installations, repos: new Map() })),
  getInstallationOwnership: gh.ownership,
}));

const url = process.env.TEST_DATABASE_URL;
const viewer = { id: "user-1" };
const userInst: AccessibleInstallation = { id: 1, accountLogin: "octo", accountType: "User" };
const orgInst: AccessibleInstallation = { id: 2, accountLogin: "acme", accountType: "Organization" };

const owner = async (): Promise<InstallationOwnership> => ({ owner: true });

function deps(): ClaimDeps {
  return {
    mintToken: vi.fn(async () => ({ token: "ghs_test", expiresAt: "2030-01-01T00:00:00.000Z" })),
    syncCheckRun: vi.fn(async () => {}),
  };
}

describe.skipIf(!url)("devices (Postgres)", () => {
  let db: Database;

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
    await db.execute(sql`TRUNCATE deploy_logs, deploys, devices, repos, installations, "user" RESTART IDENTITY CASCADE`);
    await db.insert(user).values({ id: viewer.id, name: "Octo", email: "octo@example.com" });
    await db.insert(installations).values([
      { id: 1, accountLogin: "octo", accountType: "User" },
      { id: 2, accountLogin: "acme", accountType: "Organization" },
      { id: 3, accountLogin: "elsewhere", accountType: "User" },
    ]);
    await db.insert(repos).values({ id: 201, installationId: 2, fullName: "acme/private-app" });
    gh.installations = [userInst, orgInst];
    gh.ownership.mockReset();
    gh.ownership.mockImplementation(owner);
  });

  async function agentFor(id: string): Promise<AgentDevice> {
    const [row] = await db.select().from(devices).where(sql`${devices.id} = ${id}`);
    return { id: row.id, installationId: row.installationId, name: row.name, labels: row.labels };
  }

  async function labelsOf(id: string) {
    return (await agentFor(id)).labels;
  }

  describe("ownership", () => {
    it("lets the owner enroll a device and returns its token once", async () => {
      const created = await createDevice(viewer, { installationId: 2, name: "mini", labels: ["macos"] });
      expect(created.agentToken).toMatch(/^hlagent_/);
      expect(created.device).toMatchObject({ installationId: 2, name: "mini", labels: ["macos"] });
      expect(gh.ownership).toHaveBeenCalledWith(viewer.id, orgInst);
    });

    it("refuses a member who isn't an owner, with 403 and the reason", async () => {
      gh.ownership.mockResolvedValue({ owner: false, reason: "only admins of the acme organization can manage its devices" });

      await expect(createDevice(viewer, { installationId: 2, name: "mini" })).rejects.toMatchObject({
        code: "forbidden",
        status: 403,
        message: "only admins of the acme organization can manage its devices",
      });
      expect(await db.select().from(devices)).toHaveLength(0);
    });

    it("hides installations the viewer can't access (404)", async () => {
      await expect(createDevice(viewer, { installationId: 3, name: "mini" })).rejects.toMatchObject({
        code: "not_found",
      });
      expect(gh.ownership).not.toHaveBeenCalled();
    });

    it("only lets owners revoke devices", async () => {
      const { device } = await createDevice(viewer, { installationId: 2, name: "mini" });
      gh.ownership.mockResolvedValue({ owner: false, reason: "nope" });

      await expect(deleteDevice(viewer, device.id)).rejects.toMatchObject({ code: "forbidden" });
      expect(await db.select().from(devices)).toHaveLength(1);

      gh.ownership.mockImplementation(owner);
      await deleteDevice(viewer, device.id);
      expect(await db.select().from(devices)).toHaveLength(0);
    });
  });

  describe("names and labels", () => {
    it("rejects a label equal to another device's name (409)", async () => {
      await createDevice(viewer, { installationId: 2, name: "mini" });

      await expect(
        createDevice(viewer, { installationId: 2, name: "rogue", labels: ["linux", "mini"] }),
      ).rejects.toMatchObject({ code: "conflict", status: 409 });
      expect(await db.select().from(devices)).toHaveLength(1);
    });

    it("rejects a name equal to another device's label (409)", async () => {
      await createDevice(viewer, { installationId: 2, name: "box", labels: ["gpu"] });

      await expect(createDevice(viewer, { installationId: 2, name: "gpu" })).rejects.toMatchObject({
        code: "conflict",
      });
    });

    it("rejects a duplicate name (409)", async () => {
      await createDevice(viewer, { installationId: 2, name: "mini" });
      await expect(createDevice(viewer, { installationId: 2, name: "mini" })).rejects.toMatchObject({
        code: "conflict",
      });
    });

    it("only applies within one installation", async () => {
      await createDevice(viewer, { installationId: 1, name: "mini" });
      const other = await createDevice(viewer, { installationId: 2, name: "box", labels: ["mini"] });
      expect(other.device.labels).toEqual(["mini"]);
    });

    it("drops conflicting labels on heartbeat, keeps the rest, and still succeeds", async () => {
      await createDevice(viewer, { installationId: 2, name: "mini" });
      const { device } = await createDevice(viewer, { installationId: 2, name: "box", labels: ["linux"] });
      const agent = await agentFor(device.id);

      const result = await heartbeat(agent, { version: "1.0.0", labels: ["linux", "mini", "gpu", "box"] });

      expect(result).toEqual({ labels: ["linux", "gpu", "box"], rejectedLabels: ["mini"] });
      expect(await labelsOf(device.id)).toEqual(["linux", "gpu", "box"]);
      const [row] = await db.select().from(devices).where(sql`${devices.id} = ${device.id}`);
      expect(row.lastSeenAt).not.toBeNull();
      expect(row.agentVersion).toBe("1.0.0");
    });

    it("leaves labels alone when the heartbeat doesn't send any", async () => {
      const { device } = await createDevice(viewer, { installationId: 2, name: "box", labels: ["linux"] });
      const result = await heartbeat(await agentFor(device.id), { version: "1.0.0" });
      expect(result).toEqual({ labels: ["linux"], rejectedLabels: [] });
      expect(await labelsOf(device.id)).toEqual(["linux"]);
    });

    it("a label can't steal deploys targeting another device's name, even from older rows", async () => {
      const mini = await createDevice(viewer, { installationId: 2, name: "mini" });
      const rogue = await createDevice(viewer, { installationId: 2, name: "rogue" });
      // Simulate a row written before the label rules existed.
      await db.execute(sql`UPDATE devices SET labels = '{mini}' WHERE id = ${rogue.device.id}`);
      await db.insert(deploys).values({
        repoId: 201,
        sha: "a".repeat(40),
        ref: "refs/heads/main",
        trigger: "push",
        config: { template: "docker", target: "mini" },
        target: "mini",
      });

      expect(await claimJob(await agentFor(rogue.device.id), deps())).toBeNull();
      expect((await claimJob(await agentFor(mini.device.id), deps()))?.repo).toBe("acme/private-app");
    });
  });
});
