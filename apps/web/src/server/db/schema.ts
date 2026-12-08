import { sql } from "drizzle-orm";
import {
  bigint,
  bigserial,
  boolean,
  index,
  integer,
  jsonb,
  pgEnum,
  pgTable,
  serial,
  text,
  timestamp,
  uniqueIndex,
  uuid,
} from "drizzle-orm/pg-core";
import type { HomelabConfig } from "../config/homelab-yml";
import { user } from "./auth-schema";

export * from "./auth-schema";

export const accountTypeEnum = pgEnum("account_type", ["User", "Organization"]);
export const deployTriggerEnum = pgEnum("deploy_trigger", ["push", "redeploy", "rollback"]);
export const deployStatusEnum = pgEnum("deploy_status", [
  "queued",
  "running",
  "succeeded",
  "failed",
  "rolled_back",
  "cancelled",
]);
export const logStreamEnum = pgEnum("log_stream", ["stdout", "stderr", "system"]);

export const DEPLOY_STATUSES = deployStatusEnum.enumValues;
export type DeployStatus = (typeof DEPLOY_STATUSES)[number];
export const TERMINAL_STATUSES: readonly DeployStatus[] = [
  "succeeded",
  "failed",
  "rolled_back",
  "cancelled",
];

export const STEP_STATUSES = ["pending", "running", "succeeded", "failed", "skipped"] as const;
export type StepStatus = (typeof STEP_STATUSES)[number];
export type DeployStep = {
  name: string;
  status: StepStatus;
  startedAt?: string | null;
  finishedAt?: string | null;
};

/** A GitHub App installation (a user or org account): the unit of ownership. */
export const installations = pgTable("installations", {
  id: bigint("id", { mode: "number" }).primaryKey(),
  accountLogin: text("account_login").notNull(),
  accountType: accountTypeEnum("account_type").notNull(),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  suspendedAt: timestamp("suspended_at", { withTimezone: true }),
});

export const repos = pgTable(
  "repos",
  {
    id: bigint("id", { mode: "number" }).primaryKey(),
    installationId: bigint("installation_id", { mode: "number" })
      .notNull()
      .references(() => installations.id, { onDelete: "cascade" }),
    fullName: text("full_name").notNull(),
    private: boolean("private").notNull().default(false),
    defaultBranch: text("default_branch").notNull().default("main"),
    /** Last parsed .homelab.yml; null when the repo has none. */
    config: jsonb("config").$type<HomelabConfig | null>(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("repos_full_name_key").on(t.fullName),
    index("repos_installation_idx").on(t.installationId),
  ],
);

export const devices = pgTable(
  "devices",
  {
    id: uuid("id").primaryKey().defaultRandom(),
    installationId: bigint("installation_id", { mode: "number" })
      .notNull()
      .references(() => installations.id, { onDelete: "cascade" }),
    name: text("name").notNull(),
    labels: text("labels").array().notNull().default(sql`'{}'::text[]`),
    /** sha256 (hex) of the agent token. The token itself is never stored. */
    tokenHash: text("token_hash").notNull(),
    platform: text("platform"),
    agentVersion: text("agent_version"),
    lastSeenAt: timestamp("last_seen_at", { withTimezone: true }),
    createdBy: text("created_by").references(() => user.id, { onDelete: "set null" }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("devices_installation_name_key").on(t.installationId, t.name),
    uniqueIndex("devices_token_hash_key").on(t.tokenHash),
  ],
);

export const deploys = pgTable(
  "deploys",
  {
    id: serial("id").primaryKey(),
    repoId: bigint("repo_id", { mode: "number" })
      .notNull()
      .references(() => repos.id, { onDelete: "cascade" }),
    sha: text("sha").notNull(),
    ref: text("ref").notNull(),
    commitMessage: text("commit_message"),
    commitAuthor: text("commit_author"),
    trigger: deployTriggerEnum("trigger").notNull(),
    triggeredBy: text("triggered_by").references(() => user.id, { onDelete: "set null" }),
    /** .homelab.yml at this sha. */
    config: jsonb("config").$type<HomelabConfig>().notNull(),
    target: text("target").notNull(),
    deviceId: uuid("device_id").references(() => devices.id, { onDelete: "set null" }),
    status: deployStatusEnum("status").notNull().default("queued"),
    steps: jsonb("steps").$type<DeployStep[]>().notNull().default([]),
    previousSha: text("previous_sha"),
    error: text("error"),
    checkRunId: bigint("check_run_id", { mode: "number" }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    startedAt: timestamp("started_at", { withTimezone: true }),
    finishedAt: timestamp("finished_at", { withTimezone: true }),
  },
  (t) => [
    index("deploys_repo_idx").on(t.repoId, t.id),
    index("deploys_queued_idx").on(t.id).where(sql`${t.status} = 'queued'`),
    // At most one running deploy per repo, enforced by the database.
    uniqueIndex("deploys_one_running_per_repo").on(t.repoId).where(sql`${t.status} = 'running'`),
  ],
);

export const deployLogs = pgTable(
  "deploy_logs",
  {
    id: bigserial("id", { mode: "number" }).primaryKey(),
    deployId: integer("deploy_id")
      .notNull()
      .references(() => deploys.id, { onDelete: "cascade" }),
    ts: timestamp("ts", { withTimezone: true }).notNull(),
    stream: logStreamEnum("stream").notNull(),
    line: text("line").notNull(),
  },
  (t) => [index("deploy_logs_deploy_idx").on(t.deployId, t.id)],
);
