/**
 * View types returned by the services layer. Pages and the API both use them.
 * Dates are ISO 8601 strings so the same shapes serialize to JSON unchanged.
 */
import type { DeployableTemplate as Template, HomelabConfig } from "../config/homelab-yml";
import type { DeployStatus, DeployStep, StepStatus } from "../db/schema";

export type { DeployStatus, DeployStep, HomelabConfig, StepStatus, Template };

/** The signed-in user a service call acts for. Get it from getCurrentUser() or the API session. */
export type Viewer = { id: string };

export type DeployTrigger = "push" | "redeploy" | "rollback";

export type InstallationView = {
  id: number;
  accountLogin: string;
  accountType: "User" | "Organization";
};

export type MeView = {
  user: {
    id: string;
    name: string;
    email: string;
    image: string | null;
    githubLogin: string | null;
  };
  installations: InstallationView[];
  /** The GitHub App's install page, or null when GITHUB_APP_SLUG is unset. */
  installUrl: string | null;
};

export type DeviceRef = { id: string; name: string };

export type DeployView = {
  /** Shown as `#42`. */
  id: number;
  repo: string;
  sha: string;
  shortSha: string;
  ref: string;
  commitMessage: string | null;
  commitAuthor: string | null;
  trigger: DeployTrigger;
  /** GitHub login (or name) of the user who triggered a redeploy or rollback. */
  triggeredBy: string | null;
  template: Template;
  target: string;
  device: DeviceRef | null;
  status: DeployStatus;
  steps: DeployStep[];
  previousSha: string | null;
  error: string | null;
  createdAt: string;
  startedAt: string | null;
  finishedAt: string | null;
  /** finishedAt − startedAt, when both are set. */
  durationMs: number | null;
};

/**
 * A service's state, derived from its deploys:
 * - `healthy`: the latest deploy succeeded
 * - `deploying`: a deploy is queued or running
 * - `failed` / `rolled_back`: the latest finished deploy failed
 * - `never_deployed`: no deploys yet
 */
export type ServiceState = "healthy" | "deploying" | "failed" | "rolled_back" | "cancelled" | "never_deployed";

export type ServiceView = {
  /** GitHub repo id. */
  id: number;
  /** owner/name */
  fullName: string;
  owner: string;
  name: string;
  installationId: number;
  private: boolean;
  defaultBranch: string;
  template: Template;
  target: string;
  config: HomelabConfig;
  state: ServiceState;
  /** The newest deploy of any status. */
  latestDeploy: DeployView | null;
  /** The newest successful deploy: what's running now. */
  currentDeploy: DeployView | null;
  /** The viewer has push permission, so may redeploy and roll back. */
  canDeploy: boolean;
};

export type ServiceDetailView = ServiceView & {
  /** Newest first, up to 25. */
  deploys: DeployView[];
  /** The default rollback target: the previous successful sha, if any. */
  rollbackSha: string | null;
};

export type DeployLogLine = {
  /** Monotonic id; pass the last one as `after` to fetch newer lines. */
  id: number;
  ts: string;
  stream: "stdout" | "stderr" | "system";
  line: string;
};

export type DeployLogsView = {
  lines: DeployLogLine[];
  /** Pass as `after` on the next poll. Equal to the input `after` when no new lines. */
  nextAfter: number;
  /** The deploy has finished and no more lines will arrive. */
  done: boolean;
};

export type DeviceView = {
  id: string;
  installationId: number;
  installationLogin: string;
  name: string;
  labels: string[];
  platform: string | null;
  agentVersion: string | null;
  lastSeenAt: string | null;
  /** Seen in the last 60 seconds. */
  online: boolean;
  createdAt: string;
};

export type CreatedDeviceView = {
  device: DeviceView;
  /** `hlagent_…`. Shown once; only its hash is stored. */
  agentToken: string;
};

/** What an agent receives when it claims a job. */
export type AgentJobView = {
  id: number;
  repo: string;
  sha: string;
  ref: string;
  config: HomelabConfig;
  previousSha: string | null;
  trigger: DeployTrigger;
  /** Installation token scoped to this repo with contents:read. */
  cloneToken: string;
  cloneTokenExpiresAt: string;
  cloneUrl: string;
};
