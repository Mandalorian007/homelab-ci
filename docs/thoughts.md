# Thoughts: the design

This is the working design, taken from the pitch doc ("Homelab CI/CD: pitch", December 2026). It isn't final: the open decisions are at the bottom.

## The pitch

Cloud projects deploy on merge, but local services are deployed by hand. A typical homelab has a mix of launchd or systemd services and a few compose projects on one box, and more devices tend to arrive. homelab-ci closes the gap: **merge to main, and the right box at home deploys it.**

Hand-deployed services also tend to leave a mess behind:
- `:latest` images that are months stale
- no backups of data volumes
- secrets passed as command-line flags, where `ps` can see them

## Architecture

- **Control plane = a GitHub App.** It receives `push` webhooks for `main` and posts commit and deployment statuses back. It holds the device and agent registry, the job queue and history, and the templates.
- **Agents pull work.** Each device runs one small agent that calls out to the control plane, takes jobs addressed to its device name or labels, streams logs, and reports results. Nothing listens on inbound ports.
- **Secrets come from Infisical.** Each device has its own machine identity. The agent fetches the path named in the repo's `env` at deploy time.
- **Images go through ghcr**, tagged by commit SHA.

## Templates

The control plane owns the templates. A repo can only choose one and fill in its blanks, so a repo can never define the commands that run on a box.

### `docker`

The default for anything that doesn't need the host.

1. Build the image on a build-capable agent (arm64), tag it with the commit SHA, and push it to ghcr.
2. On the target, pull the image and write a `.env` from Infisical.
3. Run `docker compose up -d` with the new tag.
4. Health check. If it fails, put the previous tag back and mark the commit red.

### `native`

For services that need tmux, Bluetooth, Keychain or host tools.

0. Refuse unless the repo is on the device's own allowlist (`agent.allow`, shared with `compose`).
1. `git fetch` the commit into a fresh per-deploy checkout (a real git working tree).
2. Run the repo's deploy command (`deploy`, default `deploy.sh`) in it, with the Infisical envs, `HOMELAB_*` variables and the login-shell `PATH`.
3. Optional health check (a URL or a command).
4. If the script or health check fails, run the repo's `rollback` command if it has one.

### The deploy script contract (native only)

The script owns activation. It follows the common release-script pattern (build, smoke-test, swap a `current` symlink, restart, roll back), but the script does all of it; the agent keeps no symlink of its own and its checkout is only source. A deploy script must:
- read the commit from its working directory and install into directories it owns
- exit non-zero on failure
- print the version it deployed as its last line (optional)

The full contract is in the native template docs.

### `compose`

For repos that bring their own Compose file (several containers, such as an app with its database). Gated by the same device allowlist as `native`, because a Compose file can mount host paths.

0. Refuse unless the repo is on the device's allowlist.
1. `git fetch` the commit into a fresh per-deploy checkout.
2. Write `env` to the `.env` next to the Compose file, and any `env_files`, mode 0600, never over a committed file.
3. `docker compose config`, and reject bind mounts into the checkout other than committed files (data there would be lost when the checkout is pruned).
4. `docker compose -p <project> up -d --build --remove-orphans --wait`, then the optional health check.
5. On failure, `up` the previous deploy's checkout again, with its secrets re-fetched.

Self-deploying the control plane with `compose` is not supported for now.

### Later: `static`

Build, then serve the files behind Caddy or Tailscale serve. A likely next template, but not for v1.

## Repo config and secrets

Each repo opts in with a `.homelab.yml` at its root. Repos without one are ignored.

```yaml
template: docker            # docker | compose | native
target: mini                # a device name, or a label like "linux"
env: infisical:/my-bot/prod
health: http://localhost:3000/health
ports: ["3000:3000"]        # docker only
volumes: ["data:/app/data"] # docker only
```

**Infisical is the only place secrets live.** The agent fetches the `env` path with its device-scoped machine identity. It then hands the values to the compose `.env` or to `deploy.sh`'s environment. Secret values never reach GitHub, the control plane database or the job logs, and the agent masks them in its output. Services read their tokens from the environment instead of taking them as flags.

To rotate a secret, change it in Infisical and redeploy. No commit is needed.

## Safety model

Public and private repos share one system safely because of three rules:

- **Only pushes to main deploy.** Pull requests and forks never trigger a job. This is the same trust boundary as Vercel.
- **Templates are fixed.** A repo picks `docker`, `compose` or `native` and fills in values. It can't add steps. `native` runs the repo's own `deploy.sh` and `compose` its own Compose file, so a device runs them only for repos on its own allowlist.
- **Agents pull work.** Agents have no inbound ports. One Infisical identity per device limits the damage if a box is compromised.

This is the reason not to use GitHub Actions self-hosted runners: a runner attached to a public repo can be reached by fork PR workflows.

## v1 scope

**In:**
- a GitHub App: push webhook in, commit status out
- a job queue with history
- an agent for macOS and Linux
- the `docker`, `compose` and `native` templates
- Infisical injection
- health check and rollback
- a CLI: `hl status`, `hl logs`, `hl redeploy`, `hl rollback`, `hl agent enroll`, each with `--json`
- in-product docs at `/docs`, with a full reference for templates and `.homelab.yml`
- a small web app (Next.js + shadcn/ui): sign in with GitHub, services, deploy and log pages, devices and enrollment. See [ux.md](ux.md).

**Out:** PR preview environments, multi-step pipelines, metrics or monitoring dashboards, auto-scaling, and multi-replica deploys. The web app stays limited to the pages in ux.md. Home-built platforms like this tend to stall on scope, so v1 stays this narrow.

**Hidden work:**
- rollback when a migration has already run
- agent self-update and reconnect
- one heavy build at a time per box
- keeping secrets out of logs

**Later (post-v1): optional backups.** A repo can opt in with a `backup` block in `.homelab.yml`. The block names the volumes or a dump command (for example `pg_dump`), plus a destination off the box. The agent takes a snapshot before each deploy and on a nightly schedule. Backups are off by default, since most services can be rebuilt. They're meant for the few services with local data worth keeping.

## Milestones

1. **Walking skeleton:** GitHub App, queue, one agent on a single device, and the `docker` template. Ship one real service (a Discord bot) end to end, with a green check run. The web app at this stage is the shell, sign-in and the deploy/log page.
2. **Native:** the `native` template and the deploy script contract. Move the first host-bound services (tmux, Bluetooth, Keychain).
3. **Hardening:** rollback, Infisical masking, agent reconnect and self-update, the `hl` CLI.
4. **Second device:** a Linux box joins by label, and the remaining Docker-easy services move over.

## Open decisions

- [ ] **Who runs it:** a self-hostable public repo only (each person runs their own control plane), or also a hosted instance that others install. A hosted instance needs tenant isolation from day one.
- [ ] **Auth library:** Better Auth or Auth.js with the GitHub App's OAuth (self-hostable, with Clerk-like UI built in shadcn) vs Clerk itself (hosted dependency). Recommended: Better Auth.
- [x] **Where the control plane runs:** self-hosted on a home box. Tailscale is the documented option: a dedicated sidecar node keeps the UI tailnet-only and funnels only the webhook path. See owner-review.md. The alternative is a cloud host such as Fly or Railway (always reachable, but another dependency).
- [ ] **Templates:** fixed only (recommended) or repo-defined.
- [ ] **Agent language:** a Go single binary (easy to cross-compile and self-update) or Bun/TypeScript (matches the Next.js control plane).
- [ ] **Host-bound services** (for example an agent gateway that drives host tools): stay native, or move to Docker and give up host tools.
- [ ] **Name:** a working name for the app. The CLI stays `hl` (decided 2026-12-08): it shares the name with a small project, [felipecsl/hl](https://github.com/felipecsl/hl), and the owner accepts that.
