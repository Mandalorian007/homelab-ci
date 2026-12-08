# UX: how people use homelab-ci

**GitHub drives.** Most of the time you're in GitHub: a check run on each commit, and the deployment in the repo's Environments sidebar. homelab-ci has three surfaces of its own: a small web app for setup and logs, the `hl` CLI for actions, and the agent on each device.

## Surfaces

```
                        ┌────────────────────────────────────────┐
                        │            GitHub (primary)            │
                        │  • check run on each commit on main    │
                        │  • "Environments" in the repo sidebar  │
                        │  • the "Details" link opens our page   │
                        └───────────────────┬────────────────────┘
                                            │
 ┌──────────────────────┐        ┌──────────▼───────────┐        ┌───────────────────────┐
 │  CLI  (hl)           │◀──────▶│  Web app             │◀──────▶│  Agent (each device)  │
 │  status / logs /     │  API   │  sign in with GitHub │ pulls  │  enroll once, then    │
 │  redeploy / rollback │        │  devices, deploys,   │ jobs   │  runs on its own      │
 │  agent enroll        │        │  logs, onboarding    │        │                       │
 │  --json everywhere   │        │                      │        │                       │
 └──────────────────────┘        └──────────────────────┘        └───────────┬───────────┘
                                                                             │ secrets
                                                                     ┌───────▼───────┐
                                                                     │   Infisical   │
                                                                     │ (device only) │
                                                                     └───────────────┘
```

## Identity

```
  GitHub account / org  ──installs──▶  homelab-ci GitHub App   = 1 tenant
          │                                    │
          │ sign in (GitHub OAuth,             ├── repos it was granted
          │ user token from the App)           ├── devices enrolled to this tenant
          ▼                                    └── deploy history
  What you can do = your role on the repo in GitHub
     (write → can redeploy and roll back · read → can see logs)
```

homelab-ci keeps no passwords and no separate roles. GitHub permissions decide who can do what.

## Onboarding

```
 ① Sign in with GitHub
        │
 ② Install the App ──▶ pick repos (all / selected)
        │
 ③ Add a device
        │   web shows:   hl agent enroll   →   code  WXYZ-1234
        │   on device:   $ hl agent enroll
        │                  Open https://<host>/device and enter WXYZ-1234
        │                  ✓ Enrolled as "mini"  labels: [macos, arm64, docker]
        │
 ④ Point the device at Infisical (on the device, never in the web app)
        │   $ hl agent infisical login --machine-identity …
        │
 ⑤ Enable a repo: add .homelab.yml
        │   later: the web app fills a form and opens a PR with the file
        ▼
 ⑥ Merge → first deploy
```

## Deploy loop

A merged PR is a push to `main`, so merging deploys. Opening or updating a PR never deploys.

```
 you                      GitHub                         homelab-ci                     device
 ───                      ──────                         ──────────                     ──────
 merge PR ──────────────▶ push to main ─── webhook ────▶ job queued
                          ◐ homelab-ci: queued   ◀────── check run created
                                                         job waiting ◀───── agent pulls
                          ◐ building…            ◀────────────────────────── build + push ghcr:sha
                          ◐ deploying to mini    ◀────────────────────────── pull, .env, compose up
                          ◐ health check         ◀────────────────────────── GET /health or "running 30s"
                          ✓ deployed  abc123     ◀────────────────────────── ok
                            Environments: mini (prod) → abc123

   on failure:            ✗ health failed, rolled back to 9f8e7d   ← "Details" → log page
```

## Web app (v1)

**Stack:** Next.js with shadcn/ui and a theme (light and dark). It should look like a standard business app: polished and mature, nothing flashy. The layout has a sidebar, a header with the account menu and a footer. It must work on mobile from day one, with the sidebar collapsing into a sheet. Sign-in and the account menu should feel like Clerk's.

**v1 pages:**
- Sign in with GitHub
- Services: every enabled repo with its device, version, state and age
- Service detail: deploy history, plus the Redeploy and Roll back actions
- Deploy detail: step timings and live, masked logs. The GitHub "Details" link points here.
- Devices: online or offline, labels, last seen, and add a device (the enrollment code)
- Device code entry (`/device`)
- Account menu: your profile, installations, sign out

**After v1:** a "Set up a repo" form that opens a PR with `.homelab.yml`.

```
┌─ homelab-ci ─────────────────────────────────────── @you ▾ ┐
│ Services                                        Devices    │
│ ─────────────────────────────────────────────── ────────── │
│ ● my-bot            docker  mini   abc123  2m   ● mini     │
│ ● api-service       docker  mini   77de01  3d     macos    │
│ ✗ nightly-job       docker  mini   rolled back  ○ nuc      │
│ ● host-tool         native  mini   v1.4.2  1h     offline  │
│                                                  4m ago    │
│                                       [+ Add a device]     │
└────────────────────────────────────────────────────────────┘

┌─ my-bot · deploy #42 ──────────────────────────────────────┐
│ abc123 "fix reconnect" by @you · mini · docker  ✓ 48s      │
│ ✓ build 31s  ✓ push 6s  ✓ pull 4s  ✓ up 2s  ✓ health 5s   │
│ ────────────────────────────────────────────────────────── │
│ 12:01:03 pulling ghcr.io/<owner>/my-bot:abc123             │
│ 12:01:07 DISCORD_TOKEN=•••••• (masked)                     │
│ 12:01:09 health ok                                         │
│ [Redeploy]  [Roll back to 9f8e7d ▾]                        │
└────────────────────────────────────────────────────────────┘
```

## CLI

Every command can do what the web app does, with the same permission checks. Every command also takes `--json` for scripts.

```
$ hl status
SERVICE          DEVICE  VERSION  STATE       AGE
my-bot           mini    abc123   healthy     2m
nightly-job      mini    9f8e7d   rolledback  1d   (abc999 failed health)

$ hl status --json | jq '.[] | select(.state != "healthy")'
$ hl rollback my-bot
```

## Safety rules for a public, multi-user design

- **The control plane never sees secret values.** It stores only the Infisical path. The agent fetches the values with its own device identity.
- **Devices decide what runs `native`.** Each agent keeps a local list of the repos or owners that may run `native` on it. The control plane can't override that list, so installing the App never gives anyone shell access to someone else's device.
- **Only pushes to main deploy.** PR events never do.

## Later

- A per-repo switch to pause deploys, or to deploy from a branch other than `main`
- "Set up a repo" → PR
