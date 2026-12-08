import "server-only";
import { eq } from "drizzle-orm";
import { getDb } from "../db";
import { deploys, devices, repos, type DeployStatus, type DeployStep } from "../db/schema";
import { baseUrl } from "../env";
import { installationOctokit } from "./app";

export const CHECK_RUN_NAME = "homelab-ci";

export type CheckRunState = {
  status: "queued" | "in_progress" | "completed";
  conclusion?: "success" | "failure" | "cancelled";
  title: string;
  summary: string;
};

type DeployForCheck = {
  id: number;
  status: DeployStatus;
  steps: DeployStep[];
  target: string;
  previousSha: string | null;
  error: string | null;
  deviceName: string | null;
};

const short = (sha: string | null) => (sha ? sha.slice(0, 7) : "");

/** Maps a deploy to its check-run state (see "Check-run mapping" in the plan). */
export function checkRunState(d: DeployForCheck): CheckRunState {
  const where = d.deviceName ? ` on ${d.deviceName}` : "";
  switch (d.status) {
    case "queued":
      return {
        status: "queued",
        title: "Queued",
        summary: `Deploy #${d.id} is waiting for a device matching \`${d.target}\`.`,
      };
    case "running": {
      const step = d.steps.find((s) => s.status === "running") ?? d.steps.findLast((s) => s.status !== "pending");
      return {
        status: "in_progress",
        title: step ? `${step.name}${where}` : `Starting${where}`,
        summary: `Deploy #${d.id} is running${where}.`,
      };
    }
    case "succeeded":
      return { status: "completed", conclusion: "success", title: `Deployed${where}`, summary: `Deploy #${d.id} succeeded${where}.` };
    case "failed":
      return {
        status: "completed",
        conclusion: "failure",
        title: "Deploy failed",
        summary: d.error ? `Deploy #${d.id} failed${where}:\n\n${d.error}` : `Deploy #${d.id} failed${where}.`,
      };
    case "rolled_back":
      return {
        status: "completed",
        conclusion: "failure",
        title: d.previousSha ? `Rolled back to ${short(d.previousSha)}` : "Rolled back",
        summary: d.error
          ? `Deploy #${d.id} failed${where} and was rolled back:\n\n${d.error}`
          : `Deploy #${d.id} failed${where} and was rolled back.`,
      };
    case "cancelled":
      return { status: "completed", conclusion: "cancelled", title: "Cancelled", summary: `Deploy #${d.id} was cancelled.` };
  }
}

export function deployDetailsUrl(deployId: number): string {
  return `${baseUrl()}/deploys/${deployId}`;
}

function toRequestFields(state: CheckRunState) {
  return {
    status: state.status,
    ...(state.conclusion ? { conclusion: state.conclusion, completed_at: new Date().toISOString() } : {}),
    output: { title: state.title.slice(0, 255), summary: state.summary.slice(0, 65000) },
  };
}

/**
 * Create or update the check run for a deploy so it matches the deploy's
 * current state. Failures are logged, never thrown: GitHub being slow or down
 * must not break a deploy.
 */
export async function syncCheckRun(deployId: number): Promise<void> {
  try {
    const db = getDb();
    const [row] = await db
      .select({
        id: deploys.id,
        status: deploys.status,
        steps: deploys.steps,
        target: deploys.target,
        previousSha: deploys.previousSha,
        error: deploys.error,
        sha: deploys.sha,
        checkRunId: deploys.checkRunId,
        deviceName: devices.name,
        fullName: repos.fullName,
        installationId: repos.installationId,
      })
      .from(deploys)
      .innerJoin(repos, eq(repos.id, deploys.repoId))
      .leftJoin(devices, eq(devices.id, deploys.deviceId))
      .where(eq(deploys.id, deployId))
      .limit(1);
    if (!row) return;
    const [owner, repo] = row.fullName.split("/");
    const octokit = await installationOctokit(row.installationId);
    const fields = toRequestFields(checkRunState(row));
    if (row.checkRunId) {
      await octokit.request("PATCH /repos/{owner}/{repo}/check-runs/{check_run_id}", {
        owner,
        repo,
        check_run_id: row.checkRunId,
        ...fields,
      });
    } else {
      const res = await octokit.request("POST /repos/{owner}/{repo}/check-runs", {
        owner,
        repo,
        name: CHECK_RUN_NAME,
        head_sha: row.sha,
        external_id: String(row.id),
        details_url: deployDetailsUrl(row.id),
        ...fields,
      });
      await db.update(deploys).set({ checkRunId: Number(res.data.id) }).where(eq(deploys.id, row.id));
    }
  } catch (err) {
    console.error(`[homelab-ci] check run sync failed for deploy #${deployId}:`, err);
  }
}

/** A failed check run for a commit whose `.homelab.yml` is invalid. */
export async function createConfigErrorCheckRun(
  installationId: number,
  fullName: string,
  sha: string,
  summary: string,
): Promise<void> {
  try {
    const [owner, repo] = fullName.split("/");
    const octokit = await installationOctokit(installationId);
    await octokit.request("POST /repos/{owner}/{repo}/check-runs", {
      owner,
      repo,
      name: CHECK_RUN_NAME,
      head_sha: sha,
      status: "completed",
      conclusion: "failure",
      completed_at: new Date().toISOString(),
      output: {
        title: "Invalid .homelab.yml",
        summary: `This commit was not deployed because \`.homelab.yml\` is invalid:\n\n${summary}`.slice(0, 65000),
      },
    });
  } catch (err) {
    console.error(`[homelab-ci] config error check run failed for ${fullName}@${sha}:`, err);
  }
}
