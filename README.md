# homelab-ci

**Merge to main, and the right box at home deploys it.** That's what Vercel, Railway or Fly do in the cloud, but for the machines on your desk and in your closet.

homelab-ci is a small, self-owned CI/CD service:

- a **GitHub App** is the control plane: it receives push webhooks and posts commit statuses
- a light **agent** runs on each device (macOS or Linux) and pulls its own jobs
- **templates** (`docker` or `native`) define how a deploy runs, and a repo only fills in the blanks
- a small **web app** and the **`hl` CLI** (with `--json`) cover setup, logs, redeploy and rollback, while GitHub stays the main UI
- secrets come from **Infisical** at deploy time and never touch GitHub or the logs

> **Status: design phase.** There's no code yet. Start with [docs/thoughts.md](docs/thoughts.md) for the design and [CLAUDE.md](CLAUDE.md) for how to work on this repo.

## Why build it

No existing tool covers Mac-native services (launchd), Docker, and several devices driven by templates. The closest options and why they don't fit are in [docs/inspiration.md](docs/inspiration.md). The core is small: a webhook, a queue, an agent and two templates.

## How it works

```mermaid
flowchart LR
  GH[GitHub<br/>repo + .homelab.yml] -- push webhook --> CP[Control plane<br/>GitHub App · templates<br/>job queue · device registry]
  CP -- commit status --> GH
  subgraph Devices
    A1[Mac mini agent<br/>launchd · compose]
    A2[Linux agent<br/>systemd · docker]
  end
  A1 -- pulls jobs --> CP
  A2 -- pulls jobs --> CP
  INF[Infisical] -- secrets at deploy --> Devices
```

1. A commit lands on `main` in a repo that has a `.homelab.yml`.
2. The control plane queues a job for the target device or label.
3. That device's agent pulls the job, fetches secrets from Infisical, and runs the template.
4. A health check passes and the commit goes green, or it fails, the previous version is restored, and the commit goes red.

## Repo config

```yaml
# .homelab.yml
template: docker            # docker | native
target: mini                # a device name, or a label like "linux"
env: infisical:/my-bot/prod
health: http://localhost:3000/health
ports: ["3000:3000"]        # docker only
volumes: ["data:/app/data"] # docker only
```

## Templates

| Template | For | Steps |
| --- | --- | --- |
| `docker` | anything that doesn't need the host | build arm64 image → push to ghcr by SHA → pull on target → `.env` from Infisical → `compose up -d` → health check → roll back on failure |
| `native` | tmux, Bluetooth, Keychain, host tools | check out into a fresh release dir → repo's `deploy.sh` with Infisical env → health check → swap `current` symlink → restart launchd/systemd unit |

## Docs

- [docs/thoughts.md](docs/thoughts.md): the design, scope, milestones and open decisions
- [docs/inspiration.md](docs/inspiration.md): prior art and why each option falls short
- [docs/ux.md](docs/ux.md): the UX: GitHub-first, the web app pages, the CLI and onboarding
- [CLAUDE.md](CLAUDE.md): context and ground rules for agents working here
