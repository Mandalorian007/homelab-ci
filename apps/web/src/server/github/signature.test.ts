import { describe, expect, it } from "vitest";
import { signWebhookBody, verifyWebhookSignature } from "./signature";

const secret = "test-secret";
const body = JSON.stringify({ zen: "Keep it logically awesome.", hook_id: 1 });

describe("verifyWebhookSignature", () => {
  it("accepts GitHub's documented example", () => {
    // From GitHub's "Validating webhook deliveries" docs.
    expect(
      verifyWebhookSignature(
        "It's a Secret to Everybody",
        "Hello, World!",
        "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17",
      ),
    ).toBe(true);
  });

  it("accepts a correct signature", () => {
    expect(verifyWebhookSignature(secret, body, signWebhookBody(secret, body))).toBe(true);
  });

  it("rejects a wrong secret or a modified body", () => {
    expect(verifyWebhookSignature("other", body, signWebhookBody(secret, body))).toBe(false);
    expect(verifyWebhookSignature(secret, body + " ", signWebhookBody(secret, body))).toBe(false);
  });

  it("rejects missing, malformed or truncated headers", () => {
    const good = signWebhookBody(secret, body);
    expect(verifyWebhookSignature(secret, body, null)).toBe(false);
    expect(verifyWebhookSignature(secret, body, "")).toBe(false);
    expect(verifyWebhookSignature(secret, body, good.replace("sha256=", "sha1="))).toBe(false);
    expect(verifyWebhookSignature(secret, body, good.slice(0, -2))).toBe(false);
    expect(verifyWebhookSignature(secret, body, good.slice(0, -1) + "z")).toBe(false);
  });

  it("rejects everything when no secret is configured", () => {
    expect(verifyWebhookSignature("", body, signWebhookBody("", body))).toBe(false);
  });
});
