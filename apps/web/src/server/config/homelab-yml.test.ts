import { describe, expect, it } from "vitest";
import {
  defaultComposeProject,
  fieldDocs,
  formatConfigErrors,
  isRepoPath,
  parseEnvShorthand,
  parseHomelabYml,
  parseScriptCommand,
} from "./homelab-yml";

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

  it("parses a full native config", () => {
    const result = parseHomelabYml(
      [
        "template: native",
        "target: mini",
        "env: infisical:/host-tool/prod",
        "health: curl -fsS http://localhost:4000/health",
        "deploy: scripts/release.sh",
        "rollback: scripts/release.sh   rollback",
      ].join("\n"),
    );
    expect(result).toEqual({
      ok: true,
      config: {
        template: "native",
        target: "mini",
        env: { provider: "infisical", path: "/host-tool", environment: "prod" },
        health: "curl -fsS http://localhost:4000/health",
        deploy: "scripts/release.sh",
        rollback: "scripts/release.sh rollback",
      },
    });
  });

  it("accepts a minimal native config (deploy.sh, no health, no rollback)", () => {
    expect(parseHomelabYml("template: native\ntarget: mini\n")).toEqual({
      ok: true,
      config: { template: "native", target: "mini" },
    });
    const url = parseHomelabYml("template: native\ntarget: mini\nhealth: http://localhost:4000/health\n");
    expect(url.ok).toBe(true);
  });

  it("rejects unsafe native script commands", () => {
    for (const bad of ["/usr/bin/env", "../deploy.sh", "a/../../b.sh", "-x", "deploy.sh $HOME", "deploy.sh; rm -rf /", "scripts/", "deploy.sh 'a b'"]) {
      const result = parseHomelabYml(`template: native\ntarget: mini\ndeploy: ${JSON.stringify(bad)}\n`);
      expect(result.ok, bad).toBe(false);
      if (!result.ok) expect(result.errors.map((e) => e.path)).toEqual(["deploy"]);
    }
    expect(parseScriptCommand("scripts/release.sh deploy --fast")).toEqual({
      path: "scripts/release.sh",
      args: ["deploy", "--fast"],
    });
  });

  it("keeps each template's fields to itself", () => {
    const native = parseHomelabYml('template: native\ntarget: mini\nports: ["3000:3000"]\nvolumes: ["d:/d"]\n');
    expect(native.ok).toBe(false);
    if (!native.ok) expect(native.errors.map((e) => e.path).sort()).toEqual(["ports", "volumes"]);

    const docker = parseHomelabYml("template: docker\ntarget: mini\ndeploy: deploy.sh\nrollback: deploy.sh rollback\n");
    expect(docker.ok).toBe(false);
    if (!docker.ok) expect(docker.errors.map((e) => e.path).sort()).toEqual(["deploy", "rollback"]);

    const cmd = parseHomelabYml("template: docker\ntarget: mini\nhealth: curl -f http://localhost/\n");
    expect(cmd.ok).toBe(false);
    if (!cmd.ok) expect(cmd.errors).toEqual([{ path: "health", message: expect.stringContaining("native and compose only") }]);

    const composeOnly = parseHomelabYml("template: docker\ntarget: mini\nfile: compose.yml\nproject: x\nenv_files:\n  a/.env: infisical:/x/prod\n");
    expect(composeOnly.ok).toBe(false);
    if (!composeOnly.ok) {
      expect(composeOnly.errors.map((e) => e.path).sort()).toEqual(["env_files", "file", "project"]);
      expect(composeOnly.errors[0].message).toBe("only the compose template uses file");
    }

    const badUrl = parseHomelabYml("template: native\ntarget: mini\nhealth: http://\n");
    expect(badUrl.ok).toBe(false);
  });

  it("parses a full compose config", () => {
    const result = parseHomelabYml(
      [
        "template: compose",
        "target: mini",
        "file: deploy/compose.yml",
        "project: my-stack",
        "env: infisical:/my-stack/prod",
        "env_files:",
        "  web/.env: infisical:/my-stack/web/prod",
        "  worker/secrets.env: infisical:/worker/staging",
        "health: docker compose ps --status running web",
      ].join("\n"),
    );
    expect(result).toEqual({
      ok: true,
      config: {
        template: "compose",
        target: "mini",
        file: "deploy/compose.yml",
        project: "my-stack",
        env: { provider: "infisical", path: "/my-stack", environment: "prod" },
        env_files: {
          "web/.env": { provider: "infisical", path: "/my-stack/web", environment: "prod" },
          "worker/secrets.env": { provider: "infisical", path: "/worker", environment: "staging" },
        },
        health: "docker compose ps --status running web",
      },
    });
  });

  it("accepts a minimal compose config, with a URL health check", () => {
    expect(parseHomelabYml("template: compose\ntarget: mini\n")).toEqual({
      ok: true,
      config: { template: "compose", target: "mini" },
    });
    expect(parseHomelabYml("template: compose\ntarget: mini\nhealth: http://localhost:8080/\n").ok).toBe(true);
  });

  it("rejects docker and native fields for compose", () => {
    const result = parseHomelabYml(
      'template: compose\ntarget: mini\nports: ["80:80"]\nvolumes: ["d:/d"]\ndeploy: deploy.sh\nrollback: deploy.sh rollback\n',
    );
    expect(result.ok).toBe(false);
    if (!result.ok) {
      expect(result.errors.map((e) => e.path).sort()).toEqual(["deploy", "ports", "rollback", "volumes"]);
      expect(result.errors.find((e) => e.path === "ports")?.message).toBe("only the docker template uses ports");
    }
  });

  it("rejects unsafe compose paths and project names", () => {
    for (const bad of ["/etc/compose.yml", "../compose.yml", "a/../b.yml", "./compose.yml", "a//b.yml", ".git/config", "compose.yml ", "a/"]) {
      const result = parseHomelabYml(`template: compose\ntarget: mini\nfile: ${JSON.stringify(bad)}\n`);
      expect(result.ok, bad).toBe(false);
      if (!result.ok) expect(result.errors.map((e) => e.path), bad).toEqual(["file"]);
    }
    for (const bad of ["/abs/.env", "../.env", "web/../../x", ".git/hooks/pre-commit", "a b/.env"]) {
      const result = parseHomelabYml(`template: compose\ntarget: mini\nenv_files:\n  ${JSON.stringify(bad)}: infisical:/x/prod\n`);
      expect(result.ok, bad).toBe(false);
    }
    const badSource = parseHomelabYml("template: compose\ntarget: mini\nenv_files:\n  web/.env: vault:/x\n");
    expect(badSource.ok).toBe(false);
    for (const bad of ["My-Stack", "-stack", "my stack", "my.stack", "a".repeat(64)]) {
      expect(parseHomelabYml(`template: compose\ntarget: mini\nproject: ${JSON.stringify(bad)}\n`).ok, bad).toBe(false);
    }
    expect(parseHomelabYml("template: compose\ntarget: mini\nproject: my_stack-2\n").ok).toBe(true);
  });

  it("rejects an env_files entry that collides with env's .env", () => {
    const root = parseHomelabYml("template: compose\ntarget: mini\nenv: infisical:/a/prod\nenv_files:\n  .env: infisical:/b/prod\n");
    expect(root.ok).toBe(false);
    if (!root.ok) expect(root.errors).toEqual([{ path: "env_files..env", message: expect.stringContaining("use env or this entry") }]);
    const sub = parseHomelabYml(
      "template: compose\ntarget: mini\nfile: deploy/compose.yml\nenv: infisical:/a/prod\nenv_files:\n  deploy/.env: infisical:/b/prod\n  .env: infisical:/c/prod\n",
    );
    expect(sub.ok).toBe(false);
    if (!sub.ok) expect(sub.errors.map((e) => e.path)).toEqual(["env_files.deploy/.env"]);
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
    expect(docs.map((d) => d.name)).toEqual([
      "template",
      "target",
      "env",
      "health",
      "ports",
      "volumes",
      "deploy",
      "rollback",
      "file",
      "project",
      "env_files",
    ]);
    for (const d of docs) {
      expect(d.description.length).toBeGreaterThan(10);
      expect(d.example).toContain(`${d.name}:`);
    }
    expect(docs.find((d) => d.name === "template")?.required).toBe(true);
    expect(docs.find((d) => d.name === "ports")).toMatchObject({ required: false, templates: ["docker"] });
    expect(docs.find((d) => d.name === "deploy")).toMatchObject({ required: false, default: "deploy.sh", templates: ["native"] });
    expect(docs.find((d) => d.name === "env_files")).toMatchObject({ required: false, templates: ["compose"] });
  });
});

describe("compose helpers", () => {
  it("derives the default project name from the repo name", () => {
    expect(defaultComposeProject("my-stack")).toBe("my-stack");
    expect(defaultComposeProject("My.Stack")).toBe("my-stack");
    expect(defaultComposeProject("_api_service")).toBe("api_service");
  });
  it("checks repo paths", () => {
    expect(isRepoPath("compose.yml")).toBe(true);
    expect(isRepoPath("deploy/.env")).toBe(true);
    expect(isRepoPath("")).toBe(false);
    expect(isRepoPath(".git/x")).toBe(false);
    expect(isRepoPath("a/./b")).toBe(false);
  });
});
