/**
 * OpenAPI schemas for the v1 API. They mirror the view types in
 * services/types.ts; the handlers are type-checked against both.
 * Each `.openapi("Name")` becomes a named component (and a Go type).
 */
import { z } from "@hono/zod-openapi";
import { DEPLOY_STATUSES, STEP_STATUSES } from "../db/schema";
import { DEPLOYABLE_TEMPLATES } from "../config/homelab-yml";

const isoDate = z.string().openapi({ format: "date-time", example: "2026-12-01T12:00:00.000Z" });
const nullableIsoDate = isoDate.nullable();

export const ErrorSchema = z
  .object({
    error: z.object({
      code: z.string().openapi({ example: "not_found" }),
      message: z.string().openapi({ example: "service not found" }),
    }),
  })
  .openapi("Error");

export const DeployStatusSchema = z.enum(DEPLOY_STATUSES).openapi("DeployStatus");
export const StepStatusSchema = z.enum(STEP_STATUSES).openapi("StepStatus");
export const TemplateSchema = z.enum(DEPLOYABLE_TEMPLATES).openapi("Template");
export const TriggerSchema = z.enum(["push", "redeploy", "rollback"]).openapi("DeployTrigger");
export const LogStreamSchema = z.enum(["stdout", "stderr", "system"]).openapi("LogStream");

export const EnvSourceSchema = z
  .object({
    provider: z.literal("infisical"),
    path: z.string().openapi({ example: "/my-bot" }),
    environment: z.string().openapi({ example: "prod" }),
  })
  .openapi("EnvSource", { description: "The parsed `env` field: where the device fetches secrets." });

export const HomelabConfigSchema = z
  .object({
    template: TemplateSchema,
    target: z.string().openapi({ example: "mini" }),
    env: EnvSourceSchema.optional(),
    health: z.string().optional().openapi({
      example: "http://localhost:3000/health",
      description: "An http(s) URL, or (native and compose only) a shell command run in the checkout.",
    }),
    ports: z.array(z.string()).optional().openapi({ example: ["3000:3000"] }),
    volumes: z.array(z.string()).optional().openapi({ example: ["data:/app/data"] }),
    deploy: z.string().optional().openapi({
      example: "scripts/release.sh",
      description: "native only: the deploy command, a repo-relative script path plus plain arguments. Omitted means deploy.sh.",
    }),
    rollback: z.string().optional().openapi({
      example: "scripts/release.sh rollback",
      description: "native only: the rollback command, run after a failed deploy or health check. Omitted means none.",
    }),
    file: z.string().optional().openapi({
      example: "compose.yml",
      description:
        "compose only: the Compose file, a repo-relative path. Omitted means the first of compose.yml, compose.yaml, docker-compose.yml, docker-compose.yaml that exists.",
    }),
    project: z.string().optional().openapi({
      example: "my-stack",
      description: "compose only: the Compose project name. Omitted means the repo name, lowercased and sanitised.",
    }),
    env_files: z.record(z.string(), EnvSourceSchema).optional().openapi({
      example: { "web/.env": { provider: "infisical", path: "/my-stack/web", environment: "prod" } },
      description: "compose only: extra secret files to write into the checkout, keyed by repo-relative path.",
    }),
  })
  .openapi("HomelabConfig", { description: "A parsed and validated `.homelab.yml`." });

export const DeployStepSchema = z
  .object({
    name: z.string().openapi({ example: "build" }),
    status: StepStatusSchema,
    startedAt: nullableIsoDate.optional(),
    finishedAt: nullableIsoDate.optional(),
  })
  .openapi("DeployStep");

// Nullable uses of a named component go through z.union([X, z.null()]) (emitted as
// anyOf [$ref, null]). `X.nullable()` can make the registered component itself
// nullable, which turns every use of it into a pointer in generated clients.
export const DeviceRefSchema = z.object({ id: z.uuid(), name: z.string() }).openapi("DeviceRef");

export const DeploySchema = z
  .object({
    id: z.number().int().openapi({ example: 42 }),
    repo: z.string().openapi({ example: "octo/my-bot" }),
    sha: z.string(),
    shortSha: z.string().openapi({ example: "abc1234" }),
    ref: z.string().openapi({ example: "refs/heads/main" }),
    commitMessage: z.string().nullable(),
    commitAuthor: z.string().nullable(),
    trigger: TriggerSchema,
    triggeredBy: z.string().nullable(),
    template: TemplateSchema,
    target: z.string(),
    device: z.union([DeviceRefSchema, z.null()]),
    status: DeployStatusSchema,
    steps: z.array(DeployStepSchema),
    previousSha: z.string().nullable(),
    error: z.string().nullable(),
    createdAt: isoDate,
    startedAt: nullableIsoDate,
    finishedAt: nullableIsoDate,
    durationMs: z.number().int().nullable(),
  })
  .openapi("Deploy");

export const ServiceStateSchema = z
  .enum(["healthy", "deploying", "failed", "rolled_back", "cancelled", "never_deployed"])
  .openapi("ServiceState");

const serviceFields = {
  id: z.number().int(),
  fullName: z.string().openapi({ example: "octo/my-bot" }),
  owner: z.string(),
  name: z.string(),
  installationId: z.number().int(),
  private: z.boolean(),
  defaultBranch: z.string(),
  template: TemplateSchema,
  target: z.string(),
  config: HomelabConfigSchema,
  state: ServiceStateSchema,
  latestDeploy: z.union([DeploySchema, z.null()]),
  currentDeploy: z.union([DeploySchema, z.null()]),
  canDeploy: z.boolean().openapi({ description: "The caller has push permission and may redeploy or roll back." }),
};

export const ServiceSchema = z.object(serviceFields).openapi("Service");

export const ServiceDetailSchema = z
  .object({
    ...serviceFields,
    deploys: z.array(DeploySchema),
    rollbackSha: z.string().nullable(),
  })
  .openapi("ServiceDetail");

export const DeployLogLineSchema = z
  .object({
    id: z.number().int(),
    ts: isoDate,
    stream: LogStreamSchema,
    line: z.string(),
  })
  .openapi("DeployLogLine");

export const DeployLogsSchema = z
  .object({
    lines: z.array(DeployLogLineSchema),
    nextAfter: z.number().int(),
    done: z.boolean(),
  })
  .openapi("DeployLogs");

export const InstallationSchema = z
  .object({
    id: z.number().int(),
    accountLogin: z.string(),
    accountType: z.enum(["User", "Organization"]),
  })
  .openapi("Installation");

export const MeSchema = z
  .object({
    user: z.object({
      id: z.string(),
      name: z.string(),
      email: z.string(),
      image: z.string().nullable(),
      githubLogin: z.string().nullable(),
    }),
    installations: z.array(InstallationSchema),
    installUrl: z.string().nullable(),
  })
  .openapi("Me");

export const DeviceSchema = z
  .object({
    id: z.uuid(),
    installationId: z.number().int(),
    installationLogin: z.string(),
    name: z.string().openapi({ example: "mini" }),
    labels: z.array(z.string()).openapi({ example: ["macos", "arm64"] }),
    platform: z.string().nullable(),
    agentVersion: z.string().nullable(),
    lastSeenAt: nullableIsoDate,
    online: z.boolean(),
    createdAt: isoDate,
  })
  .openapi("Device");

export const CreateDeviceRequestSchema = z
  .object({
    installationId: z.number().int().positive(),
    name: z.string().min(1).max(63).openapi({ example: "mini" }),
    labels: z.array(z.string().max(63)).max(20).optional().openapi({ example: ["macos", "arm64"] }),
  })
  .openapi("CreateDeviceRequest");

export const CreatedDeviceSchema = z
  .object({
    device: DeviceSchema,
    agentToken: z.string().openapi({ description: "`hlagent_…`. Shown once." }),
  })
  .openapi("CreatedDevice");

export const RollbackRequestSchema = z
  .object({
    sha: z
      .string()
      .optional()
      .openapi({ description: "A previously successful sha (7+ hex chars). Default: the previous successful sha." }),
  })
  .openapi("RollbackRequest");

export const HeartbeatRequestSchema = z
  .object({
    version: z.string().max(64).optional(),
    platform: z.string().max(64).optional().openapi({ example: "darwin/arm64" }),
    labels: z.array(z.string().max(63)).max(20).optional(),
  })
  .openapi("HeartbeatRequest");

export const HeartbeatResponseSchema = z
  .object({
    deviceId: z.uuid(),
    name: z.string(),
    labels: z.array(z.string()).openapi({ description: "The device's labels after this heartbeat." }),
    rejectedLabels: z.array(z.string()).openapi({
      description:
        "Requested labels that were dropped because another device in the installation has that name. The other labels are kept.",
    }),
  })
  .openapi("HeartbeatResponse");

export const AgentJobSchema = z
  .object({
    id: z.number().int(),
    repo: z.string(),
    sha: z.string(),
    ref: z.string(),
    config: HomelabConfigSchema,
    previousSha: z.string().nullable(),
    trigger: TriggerSchema,
    cloneToken: z.string().openapi({ description: "Installation token for this repo only, contents:read, about 1 hour." }),
    cloneTokenExpiresAt: isoDate,
    cloneUrl: z.string().openapi({ example: "https://github.com/octo/my-bot.git" }),
  })
  .openapi("AgentJob");

export const AppendLogsRequestSchema = z
  .object({
    lines: z
      .array(
        z.object({
          ts: isoDate.optional(),
          stream: LogStreamSchema,
          line: z.string(),
        }),
      )
      .max(1000),
  })
  .openapi("AppendLogsRequest");

export const AppendLogsResponseSchema = z.object({ accepted: z.number().int() }).openapi("AppendLogsResponse");

export const UpdateJobRequestSchema = z
  .object({
    status: z.enum(["running", "succeeded", "failed", "rolled_back", "cancelled"]).optional(),
    steps: z.array(DeployStepSchema).max(50).optional(),
    error: z.string().nullable().optional(),
  })
  .openapi("UpdateJobRequest");

export const UpdateJobResponseSchema = z.object({ status: DeployStatusSchema }).openapi("UpdateJobResponse");

export const HealthSchema = z
  .object({ status: z.literal("ok"), version: z.string() })
  .openapi("Health");

export const WebhookResultSchema = z
  .object({ handled: z.boolean(), detail: z.string(), deployId: z.number().int().optional() })
  .openapi("WebhookResult");
