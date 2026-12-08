# Milestone 1 build plan

This is the build spec for the walking skeleton. Agents building pieces of milestone 1 work from it. The design is in [thoughts.md](thoughts.md) and [ux.md](ux.md). Decisions made without the owner are logged in [owner-review.md](owner-review.md).

**Goal:** a push to `main` on a repo with `.homelab.yml` (`template: docker`) is deployed by an `hl` agent on the target device. GitHub shows a check run that goes green, and the web app and `hl` CLI show the deploy and its logs.

## Repo layout

```
apps/web/                 Next.js 16 app: web UI + API (control plane)
  src/app/(auth)/         sign-in
  src/app/(app)/          signed-in app shell and pages
  src/app/api/auth/[...all]/route.ts   Better Auth handler
  src/app/api/v1/[[...route]]/route.ts Hono app mount
  src/server/db/          Drizzle schema + client
  src/server/auth.ts      Better Auth config
  src/server/github/      GitHub App client, webhook handling, check runs
  src/server/services/    business logic used by BOTH API routes and pages
  src/server/api/         Hono OpenAPI routes (thin: validate → service → respond)
  scripts/openapi.ts      writes ../../openapi/openapi.json
openapi/openapi.json      generated OpenAPI 3.1 spec, committed. The contract for Go.
cli/                      Go module: the `hl` binary (CLI + agent)
  cmd/hl/main.go
  internal/api/           oapi-codegen client (generated from openapi/openapi.json)
  internal/cli/           cobra commands
  internal/agent/         agent loop + templates (docker first)
  internal/output/        table vs --json rendering
docker-compose.yml        local dev: postgres
deploy/                   production: compose.yml (db, migrate, web, tailscale sidecar), tailscale/serve.json
```

## Stack and conventions

- **Web:** Next.js 16 (App Router, Turbopack, `cacheComponents: true`), TypeScript strict, Tailwind v4, shadcn/ui (`base-nova` style, Base UI primitives, so use `render` props, not Radix `asChild`), lucide icons, next-themes, pnpm.
- **This Next.js is newer than most training data.** Read `apps/web/node_modules/next/dist/docs/` before writing code. Notes:
  - `middleware.ts` is now `proxy.ts`.
  - `params` and `searchParams` are promises.
  - With Cache Components, anything that reads cookies, headers or the database must sit inside a `<Suspense>` boundary, or the build fails. See `guides/authentication-with-cache-components.md`.
- **Auth:** Better Auth, with GitHub as the **only** sign-in provider (no email or password). It uses the GitHub App's own OAuth client ID and secret, so the stored user token can check repo permissions. Plugins: `bearer` (CLI tokens) and `device-authorization` (the `hl login` device flow, verified at `/device`).
- **DB:** Postgres with Drizzle ORM (`postgres` driver) and drizzle-kit migrations committed under `apps/web/drizzle/`.
- **API:** Hono with `@hono/zod-openapi`, mounted at `/api/v1`. The spec is served at `/api/v1/openapi.json` using `doc31` (OpenAPI 3.1). The GitHub webhook is documented in the spec's `webhooks` section. Every route has a zod schema, so the spec is always complete.
- **Go:** Go 1.24+, cobra, and a client from oapi-codegen. If Go isn't installed locally, build and test in Docker: `docker run --rm -v "$PWD":/src -w /src/cli golang:1.25 go test ./...`. Don't install system packages.
- **Builds:** a shell that exports `NODE_ENV=development` breaks `next build`. In that case run `env -u NODE_ENV pnpm build`.
- **No secrets in the repo.** It's public. Use `.env.example` with placeholders.
- **Local smoke data:** `DATABASE_URL=postgres://…@localhost:…/… pnpm db:seed-dev` (in `apps/web`, localhost only) inserts a fake installation, repo and device, plus a queued deploy, and prints an agent token and config for `hl agent run`. Without GitHub App credentials the claim fails that deploy with a clear "could not get a clone token" error.

## Tenancy and permissions (self-hosted, but safe for several users)

- Each instance runs its own GitHub App. A GitHub App **installation** (a user or org account) is the unit of ownership.
- A user signs in with GitHub. They can see a repo, and its deploys and logs, if their GitHub user token can read it. They can redeploy or roll back if they have `push` permission. Check with the GitHub API using the user's token, and cache the result briefly in memory (about 60 s).
- **Devices belong to one installation.** Only the installation's owner can enroll or remove devices: the account itself for a User installation, or an active org admin for an Organization (checked with `GET /user/memberships/orgs/{org}`, which needs the App's org "Members: read" permission). The check fails closed. Device labels may not equal another device's name in the same installation, and names may not equal another device's labels. A job for a repo can only go to devices in the same installation.
- Optional operator allowlist: when `HOMELAB_ALLOWED_ACCOUNTS=alice,acme-org` is set, only installations on those accounts are served.
- **The control plane never sees secret values.** It stores only `.homelab.yml` (which holds the Infisical path).

## Data model (Drizzle, app tables; Better Auth tables are generated)

- `installations`: `id` (GitHub installation id, bigint pk), `account_login`, `account_type` (User|Organization), `created_at`, `suspended_at`
- `repos`: `id` (GitHub repo id, bigint pk), `installation_id` fk, `full_name` (owner/name, unique), `private` bool, `default_branch`, `config` jsonb (last parsed `.homelab.yml`, null when the repo has none), `updated_at`
- `devices`: `id` uuid pk, `installation_id` fk, `name` (unique per installation), `labels` text[], `token_hash` (sha256 of the agent token), `platform`, `agent_version`, `last_seen_at`, `created_by` (user id), `created_at`
- `deploys`: `id` serial pk (shown as `#42`), `repo_id` fk, `sha`, `ref`, `commit_message`, `commit_author`, `trigger` (push|redeploy|rollback), `triggered_by` (user id, nullable), `config` jsonb (`.homelab.yml` at that sha), `target`, `device_id` fk nullable (set when claimed), `status` (queued|running|succeeded|failed|rolled_back|cancelled), `steps` jsonb (`[{name, status, started_at, finished_at}]`), `previous_sha`, `error`, `check_run_id` bigint, `created_at`, `started_at`, `finished_at`
- `deploy_logs`: `id` bigserial pk, `deploy_id` fk, `ts`, `stream` (stdout|stderr|system), `line`. Values are masked by the agent before upload.

## `.homelab.yml` (v1 schema, validated with zod)

```yaml
template: docker                 # docker | native (native = milestone 2, reject for now)
target: mini                     # device name or label
env: infisical:/my-bot/prod      # optional. Shorthand: path=/my-bot, environment=prod
health: http://localhost:3000/health   # optional. Omit → "container still running after 20s"
ports: ["3000:3000"]             # docker only, optional
volumes: ["data:/app/data"]      # docker only, optional
```

## API (all under `/api/v1`, JSON, OpenAPI 3.1)

**Users** (Better Auth session cookie from the browser, or `Authorization: Bearer <session token>` from the CLI):

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/me` | user + installations they can access |
| GET | `/services` | enabled repos visible to the user, each with its latest deploy |
| GET | `/services/{owner}/{repo}` | service + recent deploys |
| POST | `/services/{owner}/{repo}/redeploy` | new deploy of the current deployed sha (push perm) |
| POST | `/services/{owner}/{repo}/rollback` | body `{sha?}`, default = previous successful sha (push perm) |
| GET | `/deploys/{id}` | deploy detail with steps |
| GET | `/deploys/{id}/logs?after={logId}` | incremental logs, used for polling |
| GET | `/devices` | devices in the user's installations |
| POST | `/devices` | `{installationId, name, labels}` → `{device, agentToken}`. The token is shown once. |
| DELETE | `/devices/{id}` | revoke |

**Agents** (`Authorization: Bearer hlagent_…`, matched against `devices.token_hash`):

| Method | Path | Notes |
| --- | --- | --- |
| POST | `/agent/heartbeat` | `{version, platform, labels}` → updates `last_seen_at` |
| POST | `/agent/jobs/claim` | 200 with job, or 204. Claims the oldest queued deploy in this device's installation whose `target` equals the device name or one of its labels. Skips a repo that already has a running deploy. Uses `FOR UPDATE SKIP LOCKED`. The job includes `repo`, `sha`, `config`, `previousSha`, and a short-lived installation token scoped to that one repo with `contents: read`, used for cloning. |
| POST | `/agent/jobs/{id}/logs` | `{lines: [{ts, stream, line}]}` |
| PATCH | `/agent/jobs/{id}` | `{status?, steps?, error?}`. On a status change, updates the GitHub check run. |

**Webhooks:**

| Method | Path | Notes |
| --- | --- | --- |
| POST | `/webhooks/github` | Verifies `X-Hub-Signature-256` against `GITHUB_WEBHOOK_SECRET`. Handles `installation`, `installation_repositories` and `push`. A push to the repo's default branch with a valid `.homelab.yml` at that sha creates a queued deploy and a check run named `homelab-ci` with `details_url` set to `/deploys/{id}`. An invalid config produces a failed check run that explains why. Every other ref is ignored. |

Also: `GET /api/v1/openapi.json` and `GET /api/v1/health`.

Check-run mapping: queued → `queued`. running → `in_progress`, with the current step as the title. succeeded → `success`. failed or rolled_back → `failure`, with the error in the summary.

## Web pages (v1)

The shell is a shadcn `Sidebar`: logo, nav (Services, Devices), and an account menu at the bottom. The header has the sidebar trigger, a breadcrumb and a theme toggle. The footer has the version, an API spec link and a GitHub link. On mobile the sidebar becomes a sheet. The look is a mature business app, nothing flashy.

- `/docs/**`: public product docs (see below). Link them from the sidebar and footer.
- `/sign-in`: a centred card in the style of Clerk: logo, "Sign in to homelab-ci", a "Continue with GitHub" button, and fine print.
- `/` (Services): table of services: status dot, repo, template, device, version (short sha), state, age. On mobile it becomes cards.
- `/services/[owner]/[repo]`: summary, deploy history, and Redeploy and Roll back buttons (disabled without push permission).
- `/deploys/[id]`: header (sha, message, author, device, template, duration), a step timeline, and a log viewer that polls `/logs?after=` every 2 s while the deploy is running.
- `/devices`: table (online/offline from `last_seen_at` < 60 s, labels, platform, version, last seen). "Add a device" opens a dialog with the steps: `hl login`, then `hl agent enroll --name <name> --labels a,b`.
- `/device`: enter or confirm the device-flow user code (`?user_code=` prefilled), then approve or deny.
- Account menu: name and avatar, "Manage installations" (link to the GitHub App's install page), "API spec", theme, sign out.
- `proxy.ts` sends unauthenticated requests to `/sign-in?callbackURL=…` with a fast cookie-presence check. Real checks happen in the services layer.

## In-product docs (`/docs`, public, no sign-in)

Templates and their settings are what people will ask about most, so the docs are part of the product, not an afterthought. They live in the web app at `/docs`, are written in MDX, and use the same shell style with a docs sidebar.

- **Getting started:** create the GitHub App, run the control plane (docker compose), sign in, `hl login`, enroll a device, add `.homelab.yml`, merge.
- **`.homelab.yml` reference:** every field, its type, default, which templates use it, and examples. **Generated from the zod schema** in `src/server/config/homelab-yml.ts`, where every field has `.describe()` and metadata, so the docs can't drift from validation.
- **Templates:** one page per template (`docker`, plus `native` marked "coming in milestone 2"). Each page covers when to use it, its exact steps, how health checks work, rollback behavior, what's on disk on the device, the env and secrets flow, ports and volumes, and troubleshooting.
- **Secrets (Infisical):** the shorthand, machine identity setup, masking, and how rotation works.
- **Devices and agents:** enrollment, labels and targeting, the agent config file, running as a launchd or systemd service, and the `native` allowlist.
- **CLI reference:** every command and flag, plus the `--json` output shapes.
- **Security model:** what runs when, the trust boundaries, and what the control plane never sees.
- **Self-hosting:** environment variables, the GitHub App permissions, upgrades.

## `hl` binary

- Config lives at `~/.config/homelab-ci/config.json`: `server`, `token` (user session), and an `agent` block (`deviceId`, `agentToken`, Infisical settings). The file is mode 0600.
- `hl login [--server URL]`: device flow against Better Auth (`POST /api/auth/device/code`, then poll `POST /api/auth/device/token`). It prints the code and URL and opens the browser.
- `hl logout`, `hl whoami`
- `hl status`, `hl deploys <owner/repo>`, `hl logs <deploy-id> [-f]`, `hl redeploy <owner/repo>`, `hl rollback <owner/repo> [--sha]`, `hl devices`
- `hl agent enroll --name mini --labels macos,arm64 [--installation <login>]`: uses the login session to call `POST /devices`, then stores the agent token.
- `hl agent run`: heartbeat every 15 s, claim every 5 s, and run one job at a time.
- `hl agent infisical login --client-id … --client-secret … [--project-id …]`: stores Universal Auth credentials locally. Each deploy uses the Infisical project named after its repo; `--project-id` is an optional fallback.
- **Every command takes `--json`.** It prints machine-readable output to stdout, with errors as JSON on stderr and a non-zero exit code.

### Agent: `docker` template (milestone 1)

1. `clone`: shallow-fetch the sha into `~/.local/share/homelab-ci/work/<owner>/<repo>/<sha>`, using the job token (`https://x-access-token:<token>@github.com/...`). Never log the URL with the token in it.
2. `build`: `docker build -t homelab/<owner>-<repo>:<sha> .` on the target device. **ghcr is deferred**: in milestone 1 the device builds its own image (see owner-review).
3. `env`: if `env` is set, log in to Infisical with Universal Auth (`POST /api/v1/auth/universal-auth/login`), fetch secrets (`GET /api/v3/secrets/raw?workspaceId=&environment=&secretPath=`), and write a `0600` `.env` in the release directory. Add every value to the log masker.
4. `up`: write a generated `compose.yml` (one service, image by sha, `env_file`, ports, volumes, `restart: unless-stopped`, fixed `container_name`), then run `docker compose -p hl-<owner>-<repo> up -d`. Compose replaces the old container, so only one instance runs.
5. `health`: HTTP 2xx within 60 s, or the container is still running after 20 s.
6. On failure after `up`: bring back `previousSha`'s image and compose file, which stay on disk in `~/.local/share/homelab-ci/state/<owner>-<repo>.json`. The status becomes `rolled_back`. On failure before `up`, the status is `failed` and the running version is never touched.

## Workstreams

| WS | Branch | Owns | Depends on |
| --- | --- | --- | --- |
| A: backend | `ws-a-backend` | `src/server/**`, `src/app/api/**`, `proxy.ts`, drizzle, `scripts/openapi.ts`, `openapi/openapi.json`, `.env.example`, `docker-compose.yml` | none |
| B: web UI | `ws-b-ui` | `src/app/(auth)/**`, `src/app/(app)/**`, `src/components/**` (except `ui/` generated files, which may be added to), `globals.css` theme | A's services layer (start with typed mock data behind one `src/lib/data.ts` seam, then swap) |
| C: hl CLI + agent | `ws-c-cli` | `cli/**` | A's `openapi.json` (start from the API tables above, then generate) |
| D: product docs | `ws-d-docs` | `src/app/docs/**`, `content/docs/**`, MDX setup in `next.config.ts` | A's `homelab-yml.ts` schema for the generated reference (write prose first) |

Order: A and C start in parallel, with C building the command framework, config, output, login and the agent docker executor. B starts in parallel with mocks. Integration comes after A merges: B wires to the real services, and C generates its client from the real spec.
