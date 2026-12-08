import { createHmac, timingSafeEqual } from "node:crypto";

/**
 * Verify GitHub's `X-Hub-Signature-256` header (`sha256=<hex hmac>`) over the
 * raw request body, using a timing-safe comparison.
 */
export function verifyWebhookSignature(
  secret: string,
  rawBody: string | Uint8Array,
  signatureHeader: string | null | undefined,
): boolean {
  if (!secret || !signatureHeader || !signatureHeader.startsWith("sha256=")) return false;
  const hex = signatureHeader.slice("sha256=".length);
  if (!/^[0-9a-fA-F]{64}$/.test(hex)) return false;
  const expected = createHmac("sha256", secret).update(rawBody).digest();
  const received = Buffer.from(hex, "hex");
  return received.length === expected.length && timingSafeEqual(received, expected);
}

/** Compute the header value GitHub would send. Used by tests. */
export function signWebhookBody(secret: string, rawBody: string | Uint8Array): string {
  return "sha256=" + createHmac("sha256", secret).update(rawBody).digest("hex");
}
