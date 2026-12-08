import "server-only";
import { and, eq, inArray, ne, sql } from "drizzle-orm";
import { getDb, type Database } from "../db";
import { devices } from "../db/schema";
import { getInstallationOwnership, getUserAccess } from "../github/user-access";
import { generateAgentToken, hashAgentToken } from "./agent-token";
import { badRequest, conflict, forbidden, notFound } from "./errors";
import type { CreatedDeviceView, DeviceView, Viewer } from "./types";
import { selectDevices, toDeviceView } from "./views";

export { AGENT_TOKEN_PREFIX, generateAgentToken, hashAgentToken } from "./agent-token";
export const DEVICE_NAME_RE = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$/;
const MAX_LABELS = 20;
const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function normalizeLabels(labels: string[]): string[] {
  const out = [...new Set(labels.map((l) => l.trim()).filter(Boolean))];
  if (out.length > MAX_LABELS) throw badRequest(`a device can have at most ${MAX_LABELS} labels`);
  for (const l of out) {
    if (!DEVICE_NAME_RE.test(l)) throw badRequest(`invalid label "${l}": use letters, digits, '.', '_' or '-'`);
  }
  return out;
}

export type Tx = Parameters<Parameters<Database["transaction"]>[0]>[0];

/**
 * Serialize device name and label writes within one installation, so the
 * name/label rules can't be raced. Held until the transaction ends.
 */
export async function lockInstallationDevices(tx: Tx, installationId: number): Promise<void> {
  await tx.execute(sql`SELECT pg_advisory_xact_lock(hashtextextended(${`homelab-ci:devices:${installationId}`}, 0))`);
}

/**
 * The names and labels of the other devices in an installation.
 *
 * The rule: a device's labels may not equal another device's name, and a
 * device's name may not equal another device's label. Otherwise a device
 * could claim deploys that target another device by name (and receive clone
 * tokens for its repos).
 */
export async function otherDevices(tx: Tx, installationId: number, exceptId?: string) {
  const where = exceptId
    ? and(eq(devices.installationId, installationId), ne(devices.id, exceptId))
    : eq(devices.installationId, installationId);
  const rows = await tx.select({ name: devices.name, labels: devices.labels }).from(devices).where(where);
  return {
    names: new Set(rows.map((r) => r.name)),
    labels: new Set(rows.flatMap((r) => r.labels)),
  };
}

/** Devices in the installations the viewer can access. */
export async function listDevices(viewer: Viewer): Promise<DeviceView[]> {
  const access = await getUserAccess(viewer.id);
  const ids = access.installations.map((i) => i.id);
  if (ids.length === 0) return [];
  const now = Date.now();
  return (await selectDevices(inArray(devices.installationId, ids))).map((r) => toDeviceView(r, now));
}

/**
 * Only the installation's owner may enroll or revoke its devices: the account
 * itself for a User installation, an active org admin for an Organization.
 * 404 when the viewer can't see the installation at all; 403 when they can
 * but aren't (or can't be verified as) its owner.
 */
async function requireInstallationOwner(viewer: Viewer, installationId: number, what: string): Promise<void> {
  const access = await getUserAccess(viewer.id);
  const installation = access.installations.find((i) => i.id === installationId);
  if (!installation) throw notFound(what);
  const ownership = await getInstallationOwnership(viewer.id, installation);
  if (!ownership.owner) throw forbidden(ownership.reason);
}

const quoteList = (xs: string[]) => xs.map((x) => `"${x}"`).join(", ");

/**
 * Enroll a device into an installation the viewer owns. Returns the agent
 * token once; only its sha256 hash is stored.
 */
export async function createDevice(
  viewer: Viewer,
  input: { installationId: number; name: string; labels?: string[] },
): Promise<CreatedDeviceView> {
  const name = input.name.trim();
  if (!DEVICE_NAME_RE.test(name)) {
    throw badRequest("device name must be letters, digits, '.', '_' or '-', up to 63 characters");
  }
  const labels = normalizeLabels(input.labels ?? []);
  await requireInstallationOwner(viewer, input.installationId, "installation");

  const agentToken = generateAgentToken();
  const id = await getDb().transaction(async (tx) => {
    await lockInstallationDevices(tx, input.installationId);
    const others = await otherDevices(tx, input.installationId);
    if (others.names.has(name)) throw conflict(`a device named "${name}" already exists in this installation`);
    if (others.labels.has(name)) {
      throw conflict(`"${name}" is a label on another device in this installation; choose another name`);
    }
    const clashing = labels.filter((l) => others.names.has(l));
    if (clashing.length > 0) {
      throw conflict(
        `labels can't be another device's name: ${quoteList(clashing)} ${clashing.length > 1 ? "are" : "is"} already a device in this installation`,
      );
    }
    const inserted = await tx
      .insert(devices)
      .values({
        installationId: input.installationId,
        name,
        labels,
        tokenHash: hashAgentToken(agentToken),
        createdBy: viewer.id,
      })
      .onConflictDoNothing({ target: [devices.installationId, devices.name] })
      .returning({ id: devices.id });
    if (inserted.length === 0) throw conflict(`a device named "${name}" already exists in this installation`);
    return inserted[0].id;
  });
  const [row] = await selectDevices(eq(devices.id, id));
  return { device: toDeviceView(row), agentToken };
}

/** Revoke a device: its agent token stops working immediately. Owners only. */
export async function deleteDevice(viewer: Viewer, id: string): Promise<void> {
  if (!UUID_RE.test(id)) throw notFound("device");
  const db = getDb();
  const [row] = await db
    .select({ id: devices.id, installationId: devices.installationId })
    .from(devices)
    .where(eq(devices.id, id))
    .limit(1);
  if (!row) throw notFound("device");
  await requireInstallationOwner(viewer, row.installationId, "device");
  await db.delete(devices).where(eq(devices.id, id));
}
