/**
 * The v1 HTTP API: Hono + zod-openapi, mounted at /api/v1. Routes are thin:
 * authenticate, validate, call the services layer, respond.
 */
import { createRoute, OpenAPIHono, z } from "@hono/zod-openapi";
import type { Context, MiddlewareHandler } from "hono";
import pkg from "../../../package.json";
import { optionalEnv } from "../env";
import { ServiceError } from "../services/errors";
import type { AgentDevice } from "../services/agent";
import type { Viewer } from "../services/types";
import {
  AgentJobSchema,
  AppendLogsRequestSchema,
  AppendLogsResponseSchema,
  CreateDeviceRequestSchema,
  CreatedDeviceSchema,
  DeployLogsSchema,
  DeploySchema,
  DeviceSchema,
  ErrorSchema,
  HealthSchema,
  HeartbeatRequestSchema,
  HeartbeatResponseSchema,
  MeSchema,
  RollbackRequestSchema,
  ServiceDetailSchema,
  ServiceSchema,
  UpdateJobRequestSchema,
  UpdateJobResponseSchema,
  WebhookResultSchema,
} from "./schemas";

export const API_VERSION = pkg.version;

type AppEnv = { Variables: { viewer: Viewer; device: AgentDevice } };

// Server modules are imported lazily, so the OpenAPI script can build the
// spec without a database, GitHub credentials or Next.js runtime.
const services = () => import("../services");

function errorBody(code: string, message: string) {
  return { error: { code, message } };
}

const requireUser: MiddlewareHandler<AppEnv> = async (c, next) => {
  const { auth } = await import("../auth");
  const session = await auth.api.getSession({ headers: c.req.raw.headers });
  if (!session) return c.json(errorBody("unauthorized", "sign in, or send a session token as a bearer token"), 401);
  c.set("viewer", { id: session.user.id });
  await next();
};

const requireAgent: MiddlewareHandler<AppEnv> = async (c, next) => {
  const header = c.req.header("authorization") ?? "";
  const token = header.toLowerCase().startsWith("bearer ") ? header.slice(7).trim() : "";
  const { authenticateAgent } = await services();
  const device = token ? await authenticateAgent(token) : null;
  if (!device) return c.json(errorBody("unauthorized", "invalid or revoked agent token"), 401);
  c.set("device", device);
  await next();
};

const json = <T extends z.ZodType>(schema: T, description: string) => ({
  content: { "application/json": { schema } },
  description,
});
const jsonBody = <T extends z.ZodType>(schema: T) => ({
  required: true,
  content: { "application/json": { schema } },
});
const errors = {
  400: json(ErrorSchema, "Invalid request"),
  401: json(ErrorSchema, "Not authenticated"),
  403: json(ErrorSchema, "Not allowed"),
  404: json(ErrorSchema, "Not found"),
  409: json(ErrorSchema, "Conflict"),
} as const;
const userSecurity = [{ userAuth: [] }];
const agentSecurity = [{ agentAuth: [] }];

const OwnerRepoParams = z.object({
  owner: z.string().min(1).openapi({ param: { name: "owner", in: "path" }, example: "octo" }),
  repo: z.string().min(1).openapi({ param: { name: "repo", in: "path" }, example: "my-bot" }),
});
const IdParam = z.object({
  id: z.coerce.number().int().positive().openapi({ param: { name: "id", in: "path" }, example: 42 }),
});
const DeviceIdParam = z.object({
  id: z.uuid().openapi({ param: { name: "id", in: "path" } }),
});

// ---- Users ----------------------------------------------------------------

const getMe = createRoute({
  method: "get",
  path: "/me",
  operationId: "getMe",
  tags: ["users"],
  summary: "The signed-in user and the installations they can access",
  security: userSecurity,
  middleware: [requireUser] as const,
  responses: { 200: json(MeSchema, "The current user"), 401: errors[401] },
});

const listServices = createRoute({
  method: "get",
  path: "/services",
  operationId: "listServices",
  tags: ["services"],
  summary: "Enabled repos visible to the user, each with its latest deploy",
  security: userSecurity,
  middleware: [requireUser] as const,
  responses: { 200: json(z.array(ServiceSchema), "Services"), 401: errors[401] },
});

const getService = createRoute({
  method: "get",
  path: "/services/{owner}/{repo}",
  operationId: "getService",
  tags: ["services"],
  summary: "A service and its recent deploys",
  security: userSecurity,
  middleware: [requireUser] as const,
  request: { params: OwnerRepoParams },
  responses: { 200: json(ServiceDetailSchema, "The service"), 401: errors[401], 404: errors[404] },
});

const redeployService = createRoute({
  method: "post",
  path: "/services/{owner}/{repo}/redeploy",
  operationId: "redeployService",
  tags: ["services"],
  summary: "Deploy the currently deployed sha again (needs push permission)",
  security: userSecurity,
  middleware: [requireUser] as const,
  request: { params: OwnerRepoParams },
  responses: {
    201: json(DeploySchema, "The queued deploy"),
    401: errors[401],
    403: errors[403],
    404: errors[404],
    409: errors[409],
  },
});

const rollbackService = createRoute({
  method: "post",
  path: "/services/{owner}/{repo}/rollback",
  operationId: "rollbackService",
  tags: ["services"],
  summary: "Deploy an earlier successful sha (needs push permission)",
  security: userSecurity,
  middleware: [requireUser] as const,
  request: {
    params: OwnerRepoParams,
    body: { required: false, content: { "application/json": { schema: RollbackRequestSchema } } },
  },
  responses: {
    201: json(DeploySchema, "The queued deploy"),
    400: errors[400],
    401: errors[401],
    403: errors[403],
    404: errors[404],
    409: errors[409],
  },
});

const getDeploy = createRoute({
  method: "get",
  path: "/deploys/{id}",
  operationId: "getDeploy",
  tags: ["deploys"],
  summary: "A deploy with its steps",
  security: userSecurity,
  middleware: [requireUser] as const,
  request: { params: IdParam },
  responses: { 200: json(DeploySchema, "The deploy"), 401: errors[401], 404: errors[404] },
});

const getDeployLogs = createRoute({
  method: "get",
  path: "/deploys/{id}/logs",
  operationId: "getDeployLogs",
  tags: ["deploys"],
  summary: "Log lines after a given line id, for polling",
  security: userSecurity,
  middleware: [requireUser] as const,
  request: {
    params: IdParam,
    query: z.object({
      after: z.coerce
        .number()
        .int()
        .min(0)
        .optional()
        .openapi({ param: { name: "after", in: "query" }, description: "Return lines with id greater than this." }),
    }),
  },
  responses: { 200: json(DeployLogsSchema, "Log lines, oldest first"), 401: errors[401], 404: errors[404] },
});

const listDevices = createRoute({
  method: "get",
  path: "/devices",
  operationId: "listDevices",
  tags: ["devices"],
  summary: "Devices in the user's installations",
  security: userSecurity,
  middleware: [requireUser] as const,
  responses: { 200: json(z.array(DeviceSchema), "Devices"), 401: errors[401] },
});

const createDevice = createRoute({
  method: "post",
  path: "/devices",
  operationId: "createDevice",
  tags: ["devices"],
  summary: "Enroll a device. The agent token is returned once.",
  description:
    "Only the installation's owner may enroll devices: the account itself for a user installation, an active org admin for an organization. " +
    "A label may not equal another device's name in the installation, and the name may not equal another device's label (409).",
  security: userSecurity,
  middleware: [requireUser] as const,
  request: { body: jsonBody(CreateDeviceRequestSchema) },
  responses: {
    201: json(CreatedDeviceSchema, "The new device and its agent token"),
    400: errors[400],
    401: errors[401],
    403: json(ErrorSchema, "Not the installation's owner, or ownership couldn't be verified"),
    404: errors[404],
    409: errors[409],
  },
});

const deleteDevice = createRoute({
  method: "delete",
  path: "/devices/{id}",
  operationId: "deleteDevice",
  tags: ["devices"],
  summary: "Revoke a device",
  description: "Only the installation's owner may revoke devices (see createDevice).",
  security: userSecurity,
  middleware: [requireUser] as const,
  request: { params: DeviceIdParam },
  responses: {
    204: { description: "Revoked" },
    401: errors[401],
    403: json(ErrorSchema, "Not the installation's owner, or ownership couldn't be verified"),
    404: errors[404],
  },
});

// ---- Agents ---------------------------------------------------------------

const agentHeartbeat = createRoute({
  method: "post",
  path: "/agent/heartbeat",
  operationId: "agentHeartbeat",
  tags: ["agent"],
  summary: "Report the agent is alive, with its version, platform and labels",
  security: agentSecurity,
  middleware: [requireAgent] as const,
  request: { body: jsonBody(HeartbeatRequestSchema) },
  responses: { 200: json(HeartbeatResponseSchema, "Acknowledged"), 400: errors[400], 401: errors[401] },
});

const agentClaimJob = createRoute({
  method: "post",
  path: "/agent/jobs/claim",
  operationId: "agentClaimJob",
  tags: ["agent"],
  summary: "Claim the next queued deploy for this device",
  security: agentSecurity,
  middleware: [requireAgent] as const,
  responses: {
    200: json(AgentJobSchema, "A job, now running on this device"),
    204: { description: "No job available" },
    401: errors[401],
  },
});

const agentAppendLogs = createRoute({
  method: "post",
  path: "/agent/jobs/{id}/logs",
  operationId: "agentAppendLogs",
  tags: ["agent"],
  summary: "Append masked log lines to a job",
  security: agentSecurity,
  middleware: [requireAgent] as const,
  request: { params: IdParam, body: jsonBody(AppendLogsRequestSchema) },
  responses: {
    200: json(AppendLogsResponseSchema, "Lines stored"),
    400: errors[400],
    401: errors[401],
    404: errors[404],
  },
});

const agentUpdateJob = createRoute({
  method: "patch",
  path: "/agent/jobs/{id}",
  operationId: "agentUpdateJob",
  tags: ["agent"],
  summary: "Update a job's status, steps or error. Updates the GitHub check run.",
  security: agentSecurity,
  middleware: [requireAgent] as const,
  request: { params: IdParam, body: jsonBody(UpdateJobRequestSchema) },
  responses: {
    200: json(UpdateJobResponseSchema, "Updated"),
    400: errors[400],
    401: errors[401],
    404: errors[404],
    409: errors[409],
  },
});

// ---- Meta -----------------------------------------------------------------

const getHealth = createRoute({
  method: "get",
  path: "/health",
  operationId: "getHealth",
  tags: ["meta"],
  summary: "Liveness check",
  responses: { 200: json(HealthSchema, "OK") },
});

function serviceErrorResponse(c: Context, err: ServiceError) {
  return c.json(errorBody(err.code, err.message), err.status);
}

export function createApp() {
  const app = new OpenAPIHono<AppEnv>({
    defaultHook: (result, c) => {
      if (!result.success) {
        const message = result.error.issues
          .map((i) => (i.path.length ? `${i.path.join(".")}: ${i.message}` : i.message))
          .join("; ");
        return c.json(errorBody("bad_request", message), 400);
      }
    },
  }).basePath("/api/v1");

  app.onError((err, c) => {
    if (err instanceof ServiceError) return serviceErrorResponse(c, err);
    console.error("[homelab-ci] API error:", err);
    return c.json(errorBody("internal", "internal server error"), 500);
  });
  app.notFound((c) => c.json(errorBody("not_found", "no such endpoint"), 404));

  app.openAPIRegistry.registerComponent("securitySchemes", "userAuth", {
    type: "http",
    scheme: "bearer",
    description:
      "A Better Auth session token (from `hl login`'s device flow). Browsers use the session cookie instead.",
  });
  app.openAPIRegistry.registerComponent("securitySchemes", "agentAuth", {
    type: "http",
    scheme: "bearer",
    description: "A device's agent token, `hlagent_…`, from `POST /devices`.",
  });

  // Users
  app.openapi(getMe, async (c) => {
    const { getMe } = await services();
    return c.json(await getMe(c.get("viewer")), 200);
  });
  app.openapi(listServices, async (c) => {
    const { listServices } = await services();
    return c.json(await listServices(c.get("viewer")), 200);
  });
  app.openapi(getService, async (c) => {
    const { owner, repo } = c.req.valid("param");
    const { getService } = await services();
    return c.json(await getService(c.get("viewer"), owner, repo), 200);
  });
  app.openapi(redeployService, async (c) => {
    const { owner, repo } = c.req.valid("param");
    const { redeployService } = await services();
    return c.json(await redeployService(c.get("viewer"), owner, repo), 201);
  });
  app.openapi(rollbackService, async (c) => {
    const { owner, repo } = c.req.valid("param");
    let sha: string | undefined;
    if ((c.req.header("content-type") ?? "").includes("application/json")) {
      sha = c.req.valid("json")?.sha;
    }
    const { rollbackService } = await services();
    return c.json(await rollbackService(c.get("viewer"), owner, repo, sha), 201);
  });
  app.openapi(getDeploy, async (c) => {
    const { id } = c.req.valid("param");
    const { getDeploy } = await services();
    return c.json(await getDeploy(c.get("viewer"), id), 200);
  });
  app.openapi(getDeployLogs, async (c) => {
    const { id } = c.req.valid("param");
    const { after } = c.req.valid("query");
    const { getDeployLogs } = await services();
    return c.json(await getDeployLogs(c.get("viewer"), id, after ?? 0), 200);
  });
  app.openapi(listDevices, async (c) => {
    const { listDevices } = await services();
    return c.json(await listDevices(c.get("viewer")), 200);
  });
  app.openapi(createDevice, async (c) => {
    const { createDevice } = await services();
    return c.json(await createDevice(c.get("viewer"), c.req.valid("json")), 201);
  });
  app.openapi(deleteDevice, async (c) => {
    const { deleteDevice } = await services();
    await deleteDevice(c.get("viewer"), c.req.valid("param").id);
    return c.body(null, 204);
  });

  // Agents
  app.openapi(agentHeartbeat, async (c) => {
    const { heartbeat } = await services();
    const device = c.get("device");
    const { labels, rejectedLabels } = await heartbeat(device, c.req.valid("json"));
    return c.json({ deviceId: device.id, name: device.name, labels, rejectedLabels }, 200);
  });
  app.openapi(agentClaimJob, async (c) => {
    const { claimJob } = await services();
    const job = await claimJob(c.get("device"));
    if (!job) return c.body(null, 204);
    return c.json(job, 200);
  });
  app.openapi(agentAppendLogs, async (c) => {
    const { appendLogs } = await services();
    const accepted = await appendLogs(c.get("device"), c.req.valid("param").id, c.req.valid("json").lines);
    return c.json({ accepted }, 200);
  });
  app.openapi(agentUpdateJob, async (c) => {
    const { updateJob } = await services();
    const result = await updateJob(c.get("device"), c.req.valid("param").id, c.req.valid("json"));
    return c.json(result, 200);
  });

  // Meta
  app.openapi(getHealth, (c) => c.json({ status: "ok" as const, version: API_VERSION }, 200));

  // GitHub webhook: verified by signature, not documented under `paths`
  // (it's under `webhooks`), so generated clients don't get a method for it.
  app.post("/webhooks/github", async (c) => {
    const secret = optionalEnv("GITHUB_WEBHOOK_SECRET");
    if (!secret) return c.json(errorBody("not_configured", "GITHUB_WEBHOOK_SECRET is not set"), 503);
    const raw = await c.req.text();
    const { verifyWebhookSignature } = await import("../github/signature");
    if (!verifyWebhookSignature(secret, raw, c.req.header("x-hub-signature-256"))) {
      return c.json(errorBody("unauthorized", "invalid signature"), 401);
    }
    const event = c.req.header("x-github-event") ?? "";
    let payload: unknown;
    try {
      payload = JSON.parse(raw);
    } catch {
      return c.json(errorBody("bad_request", "body is not JSON"), 400);
    }
    const { handleWebhookEvent } = await import("../github/webhook");
    return c.json(await handleWebhookEvent(event, payload), 200);
  });
  app.openAPIRegistry.registerWebhook({
    method: "post",
    path: "github",
    operationId: "githubWebhook",
    tags: ["webhooks"],
    summary: "GitHub App webhook, delivered to POST /api/v1/webhooks/github",
    description:
      "Verifies `X-Hub-Signature-256` against `GITHUB_WEBHOOK_SECRET`. Handles `installation`, " +
      "`installation_repositories` and `push`. A push to the default branch with a valid `.homelab.yml` " +
      "queues a deploy and creates a `homelab-ci` check run; an invalid file gets a failed check run. " +
      "Every other ref is ignored.",
    request: {
      headers: z.object({
        "x-github-event": z.string().openapi({ example: "push" }),
        "x-hub-signature-256": z.string().openapi({ example: "sha256=…" }),
        "x-github-delivery": z.string().optional(),
      }),
      body: {
        required: true,
        description: "The GitHub webhook payload for the event.",
        content: { "application/json": { schema: z.object({}).passthrough().openapi("GitHubWebhookPayload") } },
      },
    },
    responses: {
      200: json(WebhookResultSchema, "Processed (or deliberately ignored)"),
      400: errors[400],
      401: json(ErrorSchema, "Invalid signature"),
      503: json(ErrorSchema, "Webhook secret not configured"),
    },
  });

  app.doc31("/openapi.json", openApiConfig);
  return app;
}

export const openApiConfig = {
  openapi: "3.1.0",
  info: {
    title: "homelab-ci API",
    version: API_VERSION,
    description:
      "The homelab-ci control plane API. Users authenticate with a Better Auth session (cookie or bearer " +
      "token); agents with their `hlagent_` token.",
  },
};

export type App = ReturnType<typeof createApp>;
