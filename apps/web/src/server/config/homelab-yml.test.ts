import { describe, expect, it } from "vitest";
import { fieldDocs, formatConfigErrors, parseEnvShorthand, parseHomelabYml } from "./homelab-yml";

describe("parseHomelabYml", () => {
  it("parses a full docker config and expands the env shorthand", () => {
    const result = parseHomelabYml(
      [
        "template: docker",
        "target: mini",
        "env: infisical:/my-bot/prod",
        "health: http://localhost:3000/health",
        'ports: ["3000:3000", "127.0.0.1:8080:80/tcp"]',
        'volumes: ["data:/app/data", "cache:/tmp/cache:ro"]',
      ].join("\n"),
    );
    expect(result).toEqual({
      ok: true,
      config: {
        template: "docker",
        target: "mini",
        env: { provider: "infisical", path: "/my-bot", environment: "prod" },
        health: "http://localhost:3000/health",
        ports: ["3000:3000", "127.0.0.1:8080:80/tcp"],
        volumes: ["data:/app/data", "cache:/tmp/cache:ro"],
      },
    });
  });

  it("accepts the minimal config", () => {
    expect(parseHomelabYml("template: docker\ntarget: linux\n")).toEqual({
      ok: true,
      config: { template: "docker", target: "linux" },
    });
  });

  it("rejects native for now, with a reason", () => {
    const result = parseHomelabYml("template: native\ntarget: mini\n");
    expect(result.ok).toBe(false);
    if (!result.ok) {
      expect(result.errors).toEqual([
        { path: "template", message: expect.stringContaining("milestone 2") },
      ]);
    }
  });

  it("reports missing and unknown fields", () => {
    const result = parseHomelabYml("template: docker\nfoo: 1\n");
    expect(result.ok).toBe(false);
    if (!result.ok) {
      expect(result.errors).toContainEqual({ path: "target", message: "is required" });
      expect(result.errors).toContainEqual({ path: "", message: "unknown field: foo" });
    }
  });

  it("rejects host bind mounts, bad ports, bad health URLs and bad env", () => {
    const result = parseHomelabYml(
      [
        "template: docker",
        "target: mini",
        'volumes: ["/:/host"]',
        'ports: ["abc"]',
        "health: ftp://example.invalid/",
        "env: vault:/x/prod",
      ].join("\n"),
    );
    expect(result.ok).toBe(false);
    if (!result.ok) {
      const paths = result.errors.map((e) => e.path).sort();
      expect(paths).toEqual(["env", "health", "ports.0", "volumes.0"]);
      expect(formatConfigErrors(result.errors)).toContain("`volumes.0`");
    }
  });

  it("reports YAML syntax errors and non-mapping documents", () => {
    expect(parseHomelabYml("target: [\n").ok).toBe(false);
    expect(parseHomelabYml("").ok).toBe(false);
    expect(parseHomelabYml("- a\n- b\n").ok).toBe(false);
    const dup = parseHomelabYml("template: docker\ntemplate: docker\ntarget: mini\n");
    expect(dup.ok).toBe(false);
  });
});

describe("parseEnvShorthand", () => {
  it("splits path and environment", () => {
    expect(parseEnvShorthand("infisical:/a/b/staging")).toEqual({
      provider: "infisical",
      path: "/a/b",
      environment: "staging",
    });
    expect(parseEnvShorthand("infisical:/prod")).toEqual({ provider: "infisical", path: "/", environment: "prod" });
    expect(parseEnvShorthand("infisical:/")).toBeNull();
    expect(parseEnvShorthand("infisical:/../prod")).toBeNull();
  });
});

describe("fieldDocs", () => {
  it("documents every field", () => {
    const docs = fieldDocs();
    expect(docs.map((d) => d.name)).toEqual(["template", "target", "env", "health", "ports", "volumes"]);
    for (const d of docs) {
      expect(d.description.length).toBeGreaterThan(10);
      expect(d.example).toContain(`${d.name}:`);
    }
    expect(docs.find((d) => d.name === "template")?.required).toBe(true);
    expect(docs.find((d) => d.name === "ports")).toMatchObject({ required: false, templates: ["docker"] });
  });
});
