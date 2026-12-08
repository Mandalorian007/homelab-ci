# Owner review queue

This file is where the coordinator agent works with the owner asynchronously. It holds decisions made without the owner (each one can be reversed), risky calls, and what the owner needs to provide. Newest entries go at the top of each section. Tick an item or reply inline.

## Needed from you

- **2026-12-07: walking skeleton done.** The first bot deploys end to end on the docker template: push to the default branch, then the webhook (through Funnel), the job claimed by the agent, the image built on the device, secrets from Infisical, the container healthy, and a green `homelab-ci` check run. Deploy #1 took about 36 s.

- [x] **Your call: which Infisical project does a deploy read from?** Decided 2026-12-07: the project named after the repo, with the device's project as fallback; no `.homelab.yml` override yet. M1 said "one project per device", set in the agent config. Your convention is one project per repo, named after the repo. With M1 as built, a device can only read secrets for repos whose secrets share its one project. **Recommendation:** by default the agent reads from the project whose name matches the repo, and a project can be named in `.homelab.yml` to override that. The device's machine identity is added only to the projects it deploys, so Infisical membership becomes the device-side allowlist. It's a small change in the agent plus the docs. For the first deploy, I'll point the device at that bot's own project, so nothing waits on this.
- [x] **Your OK to cut the first bot over from launchd.** Done 2026-12-07: the launchd job is unloaded (its plist is kept, so it can be reloaded to roll back). The bot must run as a single instance, and it runs today as a launchd agent. The first homelab-ci deploy has to stop and unload that agent, then start the container. Rolling back means reloading the launchd agent. Its secrets were copied into a new Infisical project named after the repo (checked by hash; details in `local/`). The image builds and runs on arm64.
- [x] **Create the GitHub App** (for dev, on your account). Done 2026-12-07. Its credentials are in Infisical, and the details are in `local/`. Steps are below. Keep the secrets out of this repo: put them in Infisical or a local `apps/web/.env`.
  - Homepage URL: your instance URL. Webhook URL: `https://<host>/api/v1/webhooks/github`. Callback URL: `https://<host>/api/auth/callback/github`.
  - Turn on "Request user authorization (OAuth) during installation" and "Expire user authorization tokens".
  - Repository permissions: **Checks: read & write**, **Contents: read**, **Metadata: read**.
  - Organization permissions: **Members: read**. This only matters if the App is ever installed on an org: enrolling a device there requires the user to be an org admin, and checking that needs this permission. On a personal account it is unused but harmless.
  - Events: **Push**. Installation and installation-repositories events are always sent.
  - "Where can this App be installed": **Only on this account**.
  - What to send back: App ID, Client ID, the install URL slug, and confirmation that the private key, client secret and webhook secret are stored.
- [x] ~~A Tailscale auth key~~ Not needed: the sidecar logs in interactively, and you click the login link once. **A Tailscale auth key for a `homelab-ci` node** (reusable: no; ephemeral: no; tag e.g. `tag:homelab-ci`). The plan is below under decisions. I'll keep it in Infisical, never in the repo. Funnel must also be allowed for that node or tag in your tailnet policy (`nodeAttrs` → `funnel`).
- [x] Done 2026-12-07 (read-only, one project; details in `local/`). **Infisical machine identity for the first device** (Universal Auth): client ID, secret and project ID, entered on the device with `hl agent infisical login`. These never go into the repo.
- [x] **OK to push to `origin`?** Yes; published as one clean commit (see below). Work is merged into local `main` but not pushed, because the repo is public.

## Decisions made (review when convenient)

- **2026-12-08: milestone 2 templates: `native` and `compose` (you delegated the design calls).**
  - **`native`:** runs the repo's own deploy script from a fresh git checkout. The script owns activation, restarts, health and self-rollback; the agent never keeps a second `current` symlink.
    - `rollback:` is optional and should be left out when the script already rolls itself back. Otherwise a failed deploy would step back twice.
    - Secrets are optional: with no `env`, Infisical isn't contacted.
    - PATH defaults to the login shell's.
  - **`compose`:** a third template for repos that ship their own Compose file (multi-container stacks, stock images). It is not a mode of `docker`.
    - `project:` lets a hand-run stack be adopted without duplicating its volumes.
    - Deploys that bind-mount untracked paths inside the per-deploy checkout are refused, because that data would be lost on the next deploy.
  - **One device-side allowlist** (`hl agent allow`) gates both `native` and `compose`, since both have host-level power. `docker` stays unrestricted (named volumes only). The old `agent.native.allow` key is migrated automatically.
  - **Scheduled jobs:** homelab-ci has no scheduler. A native repo's deploy script installs its own timed launchd/systemd units, pointing at its `current` release. A compose repo runs a small cron container. A `schedule:` field waits until something needs it.
  - **Not supported yet:** a repo with both a docker part and a native part (use `native`, with the script running `docker compose` itself), one repo fanned out to several devices, and self-deploying the control plane.

- **2026-12-07: a redeploy of an unchanged sha doesn't restart the container.** `docker compose up -d` recreates it only when the image or the resolved env changes, so a redeploy after editing secrets in Infisical does restart it, but a redeploy with nothing changed is a no-op that still runs the health check. If you want "redeploy" to mean "always restart", it's a one-flag change (`--force-recreate`).

- **2026-12-07: hosted offering deferred, not ruled out.** Milestone 1 runs on a personal GitHub App with tailnet URLs. A possible public instance on its own domain comes after M1, as a separate public GitHub App, since URLs and Apps can be moved later. Before then: a domain/name check, rate limits per installation, a privacy policy, and a shorter or long-polling agent interval for serverless costs.

- **2026-12-07: device labels come from the agent.** Each heartbeat sends the labels from the device's own config, and the server takes them as truth. To change a device's labels, change them on the device.

- **2026-12-07: only installation owners can enroll or remove devices.** On a personal account, that means you. On an org, it means an org admin. Review found that any user who could see an installation could enroll a device and give it a label matching another device's name, for example `mini`. That device would receive those deploys and their clone tokens. Labels and device names now can't collide within an installation. The fix is in the integration pass.
- **2026-12-07: volumes are named volumes only in M1.** Host bind mounts are rejected, even absolute paths. A repo that can deploy shouldn't be able to mount any path on the host. If you need a bind mount (for example `~/.config/...` for a bot), that is a later opt-in on the device side, like the `native` allowlist.
- **2026-12-07: unknown `.homelab.yml` keys are errors**, not warnings. An invalid config shows a failed check run and nothing deploys.
- **2026-12-07: redeploy = the latest successful sha. Rollback = any earlier successful sha** (a 7–40 character prefix is accepted). If the health check fails, the agent puts the previous release back automatically and the deploy shows `rolled_back`. A failed first deploy is just `failed`. Volume data is never rolled back.
- **2026-12-07: secrets shorter than 3 characters are not masked in logs.** Masking values like `1` or `on` would garble every log line. Secrets should be longer than that anyway.
- **2026-12-07: no prebuilt `hl` binaries yet.** It's built from source (`cli/README.md`). Release builds come with a later milestone.

- **2026-12-07: your deployment runs the control plane on your home box behind Tailscale. It gets its own node, so existing serves on that box stay untouched.** The host's existing tailnet URL and its ports are never touched or reused. homelab-ci gets a separate hostname. Funnel can only use ports 443, 8443 and 10000, and on a host that already serves tailnet-only services on those ports, enabling Funnel would make them public. So the control plane runs in docker compose with a **Tailscale sidecar container** that joins the tailnet as its own node (`homelab-ci.<tailnet>.ts.net`), with every port free:
  - `:443`: `tailscale serve`, **tailnet only.** The web UI, the API for `hl`, and the GitHub OAuth callback (the browser is on the tailnet) go here.
  - `:8443`: `tailscale funnel` for **only** the path `/api/v1/webhooks/github`, which is HMAC-verified. This is the only thing exposed to the internet.
  - Agents and the CLI reach it over the tailnet. For other self-hosters, the docs present Tailscale as one documented option among others, not a requirement.
- **2026-12-07: secrets for your instance (GitHub App key, webhook secret, auth secret, DB password) live in Infisical.** They're fetched with the local `infisical` CLI when the stack starts, and never written into the repo.
- **2026-12-07: no ghcr in milestone 1.** The target device builds its own image (`homelab/<owner>-<repo>:<sha>`). GitHub App installation tokens can't push to ghcr, so pushing would need a PAT or a separate build agent. That's only needed once the build device differs from the target device (milestone 4). Rollback uses the local image from the previous sha.
- **2026-12-07: `env: infisical:/my-bot/prod` shorthand.** The last segment is the Infisical environment, and the rest is the secret path. The Infisical project is picked on the device: the one named after the repo, else the device's default project (decided 2026-12-07, see above). A longer form (`env: {infisical: {project, environment, path}}`) can come later if needed.
- **2026-12-07: devices belong to a GitHub App installation.** Jobs never cross installations. Users enroll devices with `hl login`, then `hl agent enroll`. The web shows the steps, and enrollment reuses the device-code login. There's no separate enrollment-code system.
- **2026-12-07: `health:` is optional.** Without it, a deploy is healthy if the container is still running after 20 s. A bot may have no HTTP endpoint.
- **2026-12-07: permissions come from GitHub.** Read access to the repo lets you see deploys and logs. Push access lets you redeploy and roll back. The check is made with the signed-in user's own GitHub App user token.
- **2026-12-07: optional operator allowlist** `HOMELAB_ALLOWED_ACCOUNTS`, as defence in depth on top of "Only on this account".
- **2026-12-07: deploy branch = the repo's default branch** (normally `main`). Pausing deploys per repo comes later.
