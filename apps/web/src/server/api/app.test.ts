import { afterEach, describe, expect, it, vi } from "vitest";
import { signWebhookBody } from "../github/signature";
import { createApp } from "./app";

const app = createApp();
const call = (path: string, init?: RequestInit) => app.request(`http://localhost/api/v1${path}`, init);

afterEach(() => {
  vi.unstubAllEnvs();
});

describe("v1 API", () => {
  it("serves health and the OpenAPI 3.1 document", async () => {
    expect((await call("/health")).status).toBe(200);
    const doc = await (await call("/openapi.json")).json();
    expect(doc.openapi).toBe("3.1.0");
    expect(Object.keys(doc.webhooks)).toEqual(["github"]);
    expect(doc.paths["/api/v1/webhooks/github"]).toBeUndefined();
  });

  it("rejects agent calls without a valid token", async () => {
    const res = await call("/agent/jobs/claim", { method: "POST" });
    expect(res.status).toBe(401);
    expect(await res.json()).toMatchObject({ error: { code: "unauthorized" } });
  });

  it("rejects webhooks with a bad signature", async () => {
    vi.stubEnv("GITHUB_WEBHOOK_SECRET", "test-secret");
    const body = JSON.stringify({ zen: "hi" });
    const bad = await call("/webhooks/github", {
      method: "POST",
      headers: { "x-github-event": "ping", "x-hub-signature-256": signWebhookBody("wrong", body) },
      body,
    });
    expect(bad.status).toBe(401);

    const good = await call("/webhooks/github", {
      method: "POST",
      headers: { "x-github-event": "ping", "x-hub-signature-256": signWebhookBody("test-secret", body) },
      body,
    });
    expect(good.status).toBe(200);
  });
});
