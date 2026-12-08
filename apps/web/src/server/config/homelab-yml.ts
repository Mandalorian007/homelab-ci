/**
 * The `.homelab.yml` schema (v1). This file is the single source of truth:
 * validation uses it, and the docs reference is generated from it with
 * fieldDocs(), so every field carries `.describe()` and metadata.
 *
 * Kept free of server-only imports so docs pages and scripts can use it.
 */
import { parseDocument } from "yaml";
import { z } from "zod";

export const TEMPLATES = ["docker", "native", "compose"] as const;
export type Template = (typeof TEMPLATES)[number];
/** Templates a valid config can carry: all of them. */
export const DEPLOYABLE_TEMPLATES = TEMPLATES;
export type DeployableTemplate = (typeof DEPLOYABLE_TEMPLATES)[number];

/** Metadata attached to each top-level field, used to generate the docs. */
export type FieldMeta = {
  /** Human-readable type, as shown in the docs. */
  type: string;
  /** The default when the field is omitted, described in words or as a value. */
  default?: string;
  /** Templates that use this field. */
  templates: readonly Template[];
  /** A YAML snippet showing the field in use. */
  example: string;
};

const NAME_RE = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$/;
const PORT_RE = /^(?:(?:\d{1,3}\.){3}\d{1,3}:)?(?:\d{1,5}:)?\d{1,5}(?:\/(?:tcp|udp))?$/;
const VOLUME_RE = /^[a-zA-Z0-9][a-zA-Z0-9_.-]*:\/[^:\s]*(?::(?:ro|rw))?$/;
const INFISICAL_RE = /^infisical:(\/[^\s]*)$/;
/**
 * A native `deploy` or `rollback` command: a script path relative to the repo
 * root, then optional plain arguments, separated by spaces. No shell: no
 * quotes, globs, variables or redirects. The path may not start with `/` or
 * `-`, and may not contain a `..` segment.
 */
const SCRIPT_PATH_RE = /^(?![/-])(?!.*(?:^|\/)\.\.(?:\/|$))[A-Za-z0-9._/-]{1,200}$/;
const SCRIPT_ARG_RE = /^[A-Za-z0-9._/=:,@+-]{1,200}$/;
const HTTP_URL_RE = /^https?:\/\//i;
/** A compose project name, as Docker Compose accepts it. */
const PROJECT_RE = /^[a-z0-9][a-z0-9_-]{0,62}$/;
const PATH_SEGMENT_RE = /^[A-Za-z0-9._-]+$/;

/**
 * A path inside the repo, such as `deploy/compose.yml` or `web/.env`:
 * forward slashes, no leading `/`, no empty, `.` or `..` segments, nothing
 * under `.git`, and only letters, digits and `._-` in each segment.
 */
export function isRepoPath(value: string): boolean {
  if (value.length === 0 || value.length > 200) return false;
  const segments = value.split("/");
  if (segments[0] === ".git") return false;
  return segments.every((s) => s !== "." && s !== ".." && PATH_SEGMENT_RE.test(s));
}

/** The compose files the agent looks for, in order, when `file` is omitted. */
export const DEFAULT_COMPOSE_FILES = ["compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml"] as const;

/**
 * The compose project name used when `project` is omitted: the repo name,
 * lowercased, with anything outside `a-z0-9_-` replaced by `-`. The agent
 * computes the same value.
 */
export function defaultComposeProject(repoName: string): string {
  return repoName
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, "-")
    .replace(/^[^a-z0-9]+/, "")
    .slice(0, 63);
}

/** Splits a native `deploy`/`rollback` command into its script path and arguments. */
export function parseScriptCommand(value: string): { path: string; args: string[] } | null {
  const words = value.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0 || words.length > 16) return null;
  const [path, ...args] = words;
  if (!SCRIPT_PATH_RE.test(path) || path.endsWith("/")) return null;
  if (!args.every((a) => SCRIPT_ARG_RE.test(a))) return null;
  return { path, args };
}

/** The default native deploy command. */
export const DEFAULT_DEPLOY_COMMAND = "deploy.sh";

/** The parsed form of `env`. */
export type EnvSource = { provider: "infisical"; path: string; environment: string };

/**
 * Expands the `env` shorthand: `infisical:/my-bot/prod` becomes
 * path `/my-bot`, environment `prod`. The last segment is always the
 * environment; `infisical:/prod` means path `/`.
 */
export function parseEnvShorthand(value: string): EnvSource | null {
  const m = INFISICAL_RE.exec(value.trim());
  if (!m) return null;
  const segments = m[1].split("/").filter(Boolean);
  const environment = segments.pop();
  if (!environment) return null;
  if (segments.some((s) => s === "." || s === "..")) return null;
  return { provider: "infisical", path: "/" + segments.join("/"), environment };
}

const fieldMeta = new Map<string, FieldMeta>();
function field<T extends z.ZodType>(name: string, schema: T, description: string, meta: FieldMeta): T {
  fieldMeta.set(name, meta);
  return schema.describe(description).meta({ ...meta, description }) as T;
}

const template = field(
  "template",
  z.enum(TEMPLATES),
  "Which deploy template runs this repo. `docker` builds the repo's Dockerfile on the device and runs it with Docker Compose. `native` checks the repo out on the host and runs the repo's own deploy script there. `compose` runs the repo's own Docker Compose file, with as many services as it defines. The device must allowlist the repo for `native` and `compose`.",
  { type: '"docker" | "native" | "compose"', templates: ["docker", "native", "compose"], example: "template: docker" },
);

const target = field(
  "target",
  z.string().regex(NAME_RE, "must be a device name or label: letters, digits, '.', '_' or '-', up to 63 characters"),
  "The device that deploys this repo: a device name, or a label that one of your devices has (for example `linux`). The first matching online device in the repo's installation claims the job.",
  { type: "string", templates: ["docker", "native", "compose"], example: "target: mini" },
);

const envSource = z
  .string()
  .refine((v) => parseEnvShorthand(v) !== null, {
    message: "must look like infisical:/<path>/<environment>, for example infisical:/my-bot/prod",
  })
  .transform((v) => parseEnvShorthand(v) as EnvSource);

const env = field(
  "env",
  envSource.optional(),
  "Where the device fetches secrets from at deploy time, as `infisical:/<path>/<environment>`. `infisical:/my-bot/prod` reads secret path `/my-bot` in environment `prod` of the Infisical project named after the repo, using the device's own Infisical machine identity. The control plane stores only this path, never the values. With `compose`, the secrets are written to `.env` next to the compose file, for Compose's variable interpolation.",
  {
    type: "string",
    default: "no secrets are injected",
    templates: ["docker", "native", "compose"],
    example: "env: infisical:/my-bot/prod",
  },
);

const healthUrl = z.url({ protocol: /^https?$/, message: "must be an http:// or https:// URL" });

const health = field(
  "health",
  z.string().trim().min(1, "must not be empty").max(500).optional(),
  "Checked from the device after the deploy. An `http://` or `https://` URL is healthy when it returns a 2xx status within 60 seconds. With `native` and `compose`, any other value is a shell command run in the checkout, healthy when it exits 0 within 60 seconds; it is retried every 2 seconds. Without `health`, `docker` checks that the container is still running after 20 seconds, `native` skips the check, and `compose` relies on `docker compose up --wait`.",
  {
    type: "string (URL, or a command for native and compose)",
    default: "docker: container still running after 20s; native: no check; compose: up --wait",
    templates: ["docker", "native", "compose"],
    example: "health: http://localhost:3000/health",
  },
);

const ports = field(
  "ports",
  z
    .array(z.string().regex(PORT_RE, 'must be a Compose port mapping like "3000:3000" or "127.0.0.1:8080:80"'))
    .max(32)
    .optional(),
  'Ports to publish, in Docker Compose short syntax (`"host:container"`, optionally with a bind address or `/udp`).',
  {
    type: "string[]",
    default: "no ports published",
    templates: ["docker"],
    example: 'ports: ["3000:3000"]',
  },
);

const volumes = field(
  "volumes",
  z
    .array(
      z
        .string()
        .regex(
          VOLUME_RE,
          'must be a named volume like "data:/app/data" (host paths are not allowed)',
        ),
    )
    .max(32)
    .optional(),
  "Named Docker volumes to mount, as `name:/path/in/container` (optionally `:ro`). Volumes survive redeploys. Host bind mounts are not allowed, so a repo can't reach the device's filesystem.",
  {
    type: "string[]",
    default: "no volumes",
    templates: ["docker"],
    example: 'volumes: ["data:/app/data"]',
  },
);

const scriptCommand = z
  .string()
  .refine((v) => parseScriptCommand(v) !== null, {
    message:
      "must be a script path relative to the repo root, optionally followed by plain arguments, for example scripts/release.sh rollback",
  })
  .transform((v) => v.trim().split(/\s+/).join(" "));

const deploy = field(
  "deploy",
  scriptCommand.optional(),
  "The deploy command for `native`: a script in the repo, as a path from the repo root, optionally followed by plain arguments (no shell syntax). It runs in a fresh checkout of the commit, with the secrets from `env` and the `HOMELAB_*` variables in its environment. Exit 0 means deployed; anything else fails the deploy.",
  {
    type: "string",
    default: DEFAULT_DEPLOY_COMMAND,
    templates: ["native"],
    example: "deploy: scripts/release.sh",
  },
);

const rollback = field(
  "rollback",
  scriptCommand.optional(),
  "The rollback command for `native`, in the same form as `deploy`. It runs when the deploy command or the health check fails, so the script can put the previous version back. Without it, nothing runs after a failure: the deploy script is trusted to leave the previous version running.",
  {
    type: "string",
    default: "no rollback command",
    templates: ["native"],
    example: "rollback: scripts/release.sh rollback",
  },
);

const file = field(
  "file",
  z
    .string()
    .refine(isRepoPath, { message: "must be a path inside the repo, like compose.yml or deploy/compose.yml" })
    .optional(),
  "The Compose file for `compose`, as a path from the repo root. Relative paths inside it (build contexts, `env_file`) resolve from its directory, as when you run `docker compose` there by hand.",
  {
    type: "string",
    default: `the first of ${DEFAULT_COMPOSE_FILES.join(", ")} that exists`,
    templates: ["compose"],
    example: "file: deploy/compose.yml",
  },
);

const project = field(
  "project",
  z
    .string()
    .regex(PROJECT_RE, "must be a Compose project name: lowercase letters, digits, '_' or '-', up to 63 characters")
    .optional(),
  "The Compose project name for `compose`. Containers, networks and named volumes are scoped to it, so set it to the name a stack already runs under to adopt that stack without recreating its volumes.",
  {
    type: "string",
    default: "the repo name, lowercased, with other characters replaced by -",
    templates: ["compose"],
    example: "project: my-stack",
  },
);

const envFiles = field(
  "env_files",
  z
    .record(
      z.string().refine(isRepoPath, { message: "must be a path inside the repo, like web/.env" }),
      envSource,
    )
    .refine((m) => Object.keys(m).length <= 16, { message: "at most 16 files" })
    .optional(),
  "Extra secret files for `compose`, for services that read their own `env_file:`. Each key is a path inside the repo; each value is an Infisical source in the same form as `env`. The agent writes each file (mode 0600) into the checkout before `docker compose up`. A key can't name a file the repo already commits.",
  {
    type: "map of path to string",
    default: "none",
    templates: ["compose"],
    example: "env_files:\n  web/.env: infisical:/my-stack/web/prod",
  },
);

/** The directory of a repo path, "" for the root. */
function repoDir(path: string): string {
  const i = path.lastIndexOf("/");
  return i < 0 ? "" : path.slice(0, i);
}

export const homelabConfigSchema = z
  .strictObject({ template, target, env, health, ports, volumes, deploy, rollback, file, project, env_files: envFiles })
  .superRefine((cfg, ctx) => {
    for (const [key, meta] of fieldMeta) {
      if (meta.templates.includes(cfg.template) || cfg[key as keyof typeof cfg] === undefined) continue;
      const names = meta.templates.join(" and ");
      const verb = meta.templates.length > 1 ? "use" : "uses";
      ctx.addIssue({ code: "custom", path: [key], message: `only the ${names} template${meta.templates.length > 1 ? "s" : ""} ${verb} ${key}` });
    }
    if (cfg.template === "compose" && cfg.env !== undefined && cfg.env_files !== undefined) {
      // `env` is written to .env next to the compose file. With no `file`,
      // the agent's default files are all at the repo root.
      const dir = cfg.file ? repoDir(cfg.file) : "";
      const dotEnv = dir ? `${dir}/.env` : ".env";
      if (dotEnv in cfg.env_files) {
        ctx.addIssue({
          code: "custom",
          path: ["env_files", dotEnv],
          message: `${dotEnv} is where env is written; use env or this entry, not both`,
        });
      }
    }
    if (cfg.health !== undefined) {
      const isUrl = HTTP_URL_RE.test(cfg.health);
      if (isUrl && !healthUrl.safeParse(cfg.health).success) {
        ctx.addIssue({ code: "custom", path: ["health"], message: "must be a valid http:// or https:// URL" });
      } else if (!isUrl && cfg.template === "docker") {
        ctx.addIssue({
          code: "custom",
          path: ["health"],
          message: "must be an http:// or https:// URL (health commands are for native and compose only)",
        });
      }
    }
  })
  .describe("The `.homelab.yml` file at the root of a repo. A repo without one is never deployed.");

export type HomelabConfigInput = z.input<typeof homelabConfigSchema>;
/** A valid config. */
export type HomelabConfig = z.output<typeof homelabConfigSchema>;

export type ConfigError = { path: string; message: string };
export type ParseResult = { ok: true; config: HomelabConfig } | { ok: false; errors: ConfigError[] };

/** Parse and validate the text of a `.homelab.yml` file. Never throws. */
export function parseHomelabYml(text: string): ParseResult {
  const doc = parseDocument(text, { prettyErrors: false, uniqueKeys: true });
  if (doc.errors.length > 0) {
    return {
      ok: false,
      errors: doc.errors.map((e) => ({ path: "", message: `YAML: ${e.message.split("\n")[0]}` })),
    };
  }
  const data: unknown = doc.toJS();
  if (data === null || data === undefined) {
    return { ok: false, errors: [{ path: "", message: "the file is empty" }] };
  }
  if (typeof data !== "object" || Array.isArray(data)) {
    return { ok: false, errors: [{ path: "", message: "the file must be a YAML mapping (key: value pairs)" }] };
  }
  const result = homelabConfigSchema.safeParse(data);
  if (result.success) return { ok: true, config: result.data as HomelabConfig };
  return {
    ok: false,
    errors: result.error.issues.map((issue) => {
      const path = issue.path.map(String).join(".");
      if (issue.code === "unrecognized_keys") {
        return { path, message: `unknown field${issue.keys.length > 1 ? "s" : ""}: ${issue.keys.join(", ")}` };
      }
      if (issue.code === "invalid_type" && issue.input === undefined) {
        return { path, message: "is required" };
      }
      return { path, message: issue.message };
    }),
  };
}

/** One line per error, for check-run summaries and CLI output. */
export function formatConfigErrors(errors: ConfigError[]): string {
  return errors.map((e) => (e.path ? `- \`${e.path}\`: ${e.message}` : `- ${e.message}`)).join("\n");
}

export type FieldDoc = {
  name: string;
  type: string;
  required: boolean;
  default: string | null;
  templates: Template[];
  description: string;
  example: string;
};

/** The reference docs for every top-level field, in file order. */
export function fieldDocs(): FieldDoc[] {
  const shape = homelabConfigSchema.shape;
  return (Object.keys(shape) as (keyof typeof shape)[]).map((name) => {
    const schema = shape[name];
    const meta = fieldMeta.get(name);
    if (!meta) throw new Error(`missing docs metadata for .homelab.yml field ${name}`);
    return {
      name,
      type: meta.type,
      required: !schema.safeParse(undefined).success,
      default: meta.default ?? null,
      templates: [...meta.templates],
      description: schema.description ?? "",
      example: meta.example,
    };
  });
}
