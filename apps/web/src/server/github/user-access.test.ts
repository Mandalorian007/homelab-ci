import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getInstallationOwnership, invalidateUserAccess, type AccessibleInstallation } from "./user-access";

const token = vi.hoisted(() => ({ value: "ghu_test" as string | null }));
vi.mock("../auth", () => ({ getGitHubAccessToken: vi.fn(async () => token.value) }));

const userInst: AccessibleInstallation = { id: 1, accountLogin: "Octo", accountType: "User" };
const orgInst: AccessibleInstallation = { id: 2, accountLogin: "acme", accountType: "Organization" };

function respond(routes: Record<string, [number, unknown]>) {
  const fetchMock = vi.fn(async (input: string | URL | Request) => {
    const path = new URL(String(input)).pathname;
    const [status, body] = routes[path] ?? [404, { message: "Not Found" }];
    return new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

beforeEach(() => {
  token.value = "ghu_test";
  invalidateUserAccess();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("getInstallationOwnership", () => {
  it("a user installation is owned by that user (login match is case-insensitive)", async () => {
    respond({ "/user": [200, { login: "octo" }] });
    expect(await getInstallationOwnership("u1", userInst)).toEqual({ owner: true });
  });

  it("someone else can't own a user installation", async () => {
    respond({ "/user": [200, { login: "mallory" }] });
    expect(await getInstallationOwnership("u1", userInst)).toMatchObject({ owner: false });
  });

  it("an active org admin owns an org installation", async () => {
    const fetchMock = respond({ "/user/memberships/orgs/acme": [200, { role: "admin", state: "active" }] });
    expect(await getInstallationOwnership("u1", orgInst)).toEqual({ owner: true });
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it.each([
    [{ role: "member", state: "active" }],
    [{ role: "admin", state: "pending" }],
  ])("an org member that isn't an active admin is not an owner: %o", async (membership) => {
    respond({ "/user/memberships/orgs/acme": [200, membership] });
    expect(await getInstallationOwnership("u1", orgInst)).toEqual({
      owner: false,
      reason: "only admins of the acme organization can manage its devices",
    });
  });

  it("fails closed when the membership can't be read (missing Members: read)", async () => {
    respond({ "/user/memberships/orgs/acme": [403, { message: "Resource not accessible by integration" }] });
    const result = await getInstallationOwnership("u1", orgInst);
    expect(result.owner).toBe(false);
    expect(!result.owner && result.reason).toContain("Members: read");
  });

  it("fails closed without a GitHub token", async () => {
    token.value = null;
    respond({});
    expect(await getInstallationOwnership("u1", orgInst)).toMatchObject({ owner: false });
  });

  it("caches definite answers, but not failures to verify", async () => {
    const ok = respond({ "/user/memberships/orgs/acme": [200, { role: "admin", state: "active" }] });
    await getInstallationOwnership("u1", orgInst);
    await getInstallationOwnership("u1", orgInst);
    expect(ok).toHaveBeenCalledTimes(1);

    invalidateUserAccess();
    const failing = respond({ "/user/memberships/orgs/acme": [502, {}] });
    await getInstallationOwnership("u1", orgInst);
    await getInstallationOwnership("u1", orgInst);
    expect(failing).toHaveBeenCalledTimes(2);
  });
});
