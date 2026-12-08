/**
 * The `.homelab.yml` schema (v1). This file is the single source of truth:
 * validation uses it, and the docs reference is generated from it with
 * fieldDocs(), so every field carries `.describe()` and metadata.
 *
 * Kept free of server-only imports so docs pages and scripts can use it.
 */
import { parseDocument } from "yaml";
import { z } from "zod";

export const TEMPLATES = ["docker", "native"] as const;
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
  "Which deploy template runs this repo. `docker` builds the repo's Dockerfile on the device and runs it with Docker Compose. `native` checks the repo out on the host and runs the repo's own deploy script there; the device must allowlist the repo.",
  { type: '"docker" | "native"', templates: ["docker", "native"], example: "template: docker" },
);

const target = field(
  "target",
  z.string().regex(NAME_RE, "must be a device name or label: letters, digits, '.', '_' or '-', up to 63 characters"),
  "The device that deploys this repo: a device name, or a label that one of your devices has (for example `linux`). The first matching online device in the repo's installation claims the job.",
  { type: "string", templates: ["docker", "native"], example: "target: mini" },
);

const env = field(
  "env",
  z
    .string()
    .refine((v) => parseEnvShorthand(v) !== null, {
      message: "must look like infisical:/<path>/<environment>, for example infisical:/my-bot/prod",
    })
    .transform((v) => parseEnvShorthand(v) as EnvSource)
    .optional(),
  "Where the device fetches secrets from at deploy time, as `infisical:/<path>/<environment>`. `infisical:/my-bot/prod` reads secret path `/my-bot` in environment `prod` of the Infisical project named after the repo, using the device's own Infisical machine identity. The control plane stores only this path, never the values.",
  {
    type: "string",
    default: "no secrets are injected",
    templates: ["docker", "native"],
    example: "env: infisical:/my-bot/prod",
  },
);

const healthUrl = z.url({ protocol: /^https?$/, message: "must be an http:// or https:// URL" });

const health = field(
  "health",
  z.string().trim().min(1, "must not be empty").max(500).optional(),
  "Checked from the device after the deploy. An `http://` or `https://` URL is healthy when it returns a 2xx status within 60 seconds. With `native`, any other value is a shell command run in the checkout (with the deploy's environment), healthy when it exits 0 within 60 seconds; it is retried every 2 seconds. Without `health`, `docker` checks that the container is still running after 20 seconds, and `native` skips the check.",
  {
    type: "string (URL, or a command for native)",
    default: "docker: container still running after 20s; native: no check",
    templates: ["docker", "native"],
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

const DOCKER_ONLY = ["ports", "volumes"] as const;
const NATIVE_ONLY = ["deploy", "rollback"] as const;

export const homelabConfigSchema = z
  .strictObject({ template, target, env, health, ports, volumes, deploy, rollback })
  .superRefine((cfg, ctx) => {
    const only = cfg.template === "docker" ? NATIVE_ONLY : DOCKER_ONLY;
    for (const key of only) {
      if (cfg[key] !== undefined) {
        const other = cfg.template === "docker" ? "native" : "docker";
        ctx.addIssue({ code: "custom", path: [key], message: `only the ${other} template uses ${key}` });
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
          message: "must be an http:// or https:// URL (health commands are native only)",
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
