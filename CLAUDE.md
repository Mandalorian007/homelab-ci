# CLAUDE.md

This is context for agents working in homelab-ci. Read it first, then [docs/thoughts.md](docs/thoughts.md).

## What this is

homelab-ci is a self-owned CI/CD service for home machines: merge to main, and the right device deploys it. It has four parts:
- a GitHub App control plane
- pull-based agents on each device (macOS and Linux)
- central `docker` and `native` templates
- Infisical secrets at deploy time

**Status: milestone 1 (walking skeleton) is being built.** The build spec is [docs/m1-plan.md](docs/m1-plan.md). The code is in `apps/web` (Next.js control plane + API) and `cli/` (the Go `hl` binary).

## Where the context lives

| File | What's in it |
| --- | --- |
| [docs/thoughts.md](docs/thoughts.md) | Architecture, templates, config, safety model, v1 scope, milestones, open decisions |
| [docs/inspiration.md](docs/inspiration.md) | Prior art surveyed, and what we borrow from each |
| [docs/ux.md](docs/ux.md) | UX vision: surfaces, identity, onboarding, deploy loop, web app pages, CLI |
| [docs/m1-plan.md](docs/m1-plan.md) | Milestone 1 build spec: layout, data model, API, agent, workstreams |
| [docs/owner-review.md](docs/owner-review.md) | Async queue: decisions awaiting the owner's review, and what's needed from the owner |

**Private notes:** `local/` is gitignored. It holds the owner's own deployment details: hostnames, tailnet, ports, the service inventory (`local/inventory.md`) and account specifics. Read it when working on the owner's deployment. Never copy its contents into tracked files: tracked docs describe the design generically.

## How we got here

- Cloud projects (Vercel, Railway, Fly and the like) deploy on merge to main, but local services get deployed by hand. The goal is to close that gap before more devices arrive.
- We surveyed existing products (see inspiration.md) and found nothing that does Mac-native, Docker, multi-device and templates together.
- The owner wants deployment kept separate from the repos: "a CI that is just connected to GitHub", with a template plus a small YAML file per repo, like the work CI/CD they're used to.
- Docker is preferred where the host isn't needed ("a lot of ease from a docker image with some envs"). Native stays native when it needs tmux, Bluetooth, Keychain or host CLIs.
- The owner suggested Infisical env injection and liked it.
- Users have a real mix of public and private repos: a public repo may still be deployed for personal use, next to strictly private ones (for example, an app holding financial data). This is why the safety model matters.

## Decisions already made

- Deploys are triggered by push to `main` only. PRs and forks never deploy.
- Agents pull jobs, and there are no inbound ports on devices.
- Templates live in the control plane, not in repos. A repo picks one and fills in values in `.homelab.yml`.
- v1 templates are `docker` and `native`. `static` comes later.
- Secrets live only in Infisical, with one machine identity per device. They are masked in logs and never stored by the control plane.
- GitHub drives: the check run and the Environments sidebar are the main UI. Users sign in with GitHub, and GitHub repo permissions decide who can redeploy or roll back.
- v1 includes a small web app: Next.js, shadcn/ui and a theme, a standard business look with sidebar, header and footer, mobile-responsive from day one, and a Clerk-like sign-in. The pages are listed in docs/ux.md.
- Every CLI command supports `--json`.
- The design must be safe for many users: the control plane never sees secret values, and devices keep their own allowlist for `native`.
- Optional backups come after v1, as an opt-in `backup` block in `.homelab.yml`.

## Open decisions: ask the owner, don't decide alone

Who runs it (self-host only vs also hosted), the auth library, the control plane host (home box vs cloud), fixed vs repo-defined templates, the agent language (Go vs Bun), whether host-bound services stay native or move to Docker, and the name. Details are in thoughts.md.

## Ground rules

- **Keep v1 narrow.** Earlier home-built platforms stalled from scope creep. Don't grow the web app beyond the pages in docs/ux.md, and don't add PR previews, multi-step pipelines or plugin systems without the owner asking.
- **This repo is public.** Never commit secrets, tokens, tailnet hostnames, IPs, App or Infisical ids, real Infisical paths, home paths, or personal data. Don't name the owner's private repos, services or machines: use generic examples (`my-bot`, `api-service`, `mini`). Keep the design independent of the owner's local setup; their specifics live in `local/`.
- **Talk about the model before building big.** The owner prefers to agree on the approach before code lands. Propose, then build.
- **Ship the walking skeleton first:** one real bot on the docker template, end to end, with a green commit status, before anything else.
- **Be concise.** The owner wants clear recommendations and the key inputs needed from them, not long surveys.
