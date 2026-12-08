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
/**
 * Templates a valid config can carry in milestone 1. `native` is in TEMPLATES
 * so the parser can reject it with a clear message; it moves here in M2.
 */
export const DEPLOYABLE_TEMPLATES = ["docker"] as const;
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
  "Which deploy template runs this repo. `docker` builds the repo's Dockerfile on the device and runs it with Docker Compose. `native` runs the repo's own `deploy.sh` on the host (coming in milestone 2, rejected for now).",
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

const health = field(
  "health",
  z
    .url({ protocol: /^https?$/, message: "must be an http:// or https:// URL" })
    .optional(),
  "An HTTP URL, checked from the device after the deploy starts. The deploy is healthy when it returns a 2xx status within 60 seconds. Without it, the deploy is healthy if the container is still running after 20 seconds.",
  {
    type: "string (URL)",
    default: "container still running after 20s",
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

const DOCKER_ONLY = ["ports", "volumes"] as const;

export const homelabConfigSchema = z
  .strictObject({ template, target, env, health, ports, volumes })
  .superRefine((cfg, ctx) => {
    if (cfg.template === "native") {
      ctx.addIssue({
        code: "custom",
        path: ["template"],
        message: "the native template is coming in milestone 2; use docker for now",
      });
    }
    if (cfg.template !== "docker") {
      for (const key of DOCKER_ONLY) {
        if (cfg[key] !== undefined) {
          ctx.addIssue({ code: "custom", path: [key], message: `only the docker template uses ${key}` });
        }
      }
    }
  })
  .describe("The `.homelab.yml` file at the root of a repo. A repo without one is never deployed.");

export type HomelabConfigInput = z.input<typeof homelabConfigSchema>;
/** A valid config. superRefine rejects `native`, so `template` is narrowed. */
export type HomelabConfig = Omit<z.output<typeof homelabConfigSchema>, "template"> & {
  template: DeployableTemplate;
};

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
