# Inspiration and prior art

We surveyed existing tools in December 2026. None covers Mac-native services, Docker and several devices with central templates together. Each one gets a piece right, and these are the pieces worth borrowing.

## Closest fits

| Option | What it gets right | Where it falls short here |
| --- | --- | --- |
| [GitHub Actions self-hosted runners](https://docs.github.com/en/actions/hosting-your-own-runners) | The closest model. Reusable workflows act as templates, and the runner runs natively on macOS. | A runner attached to a public repo can be reached by fork PR workflows. Workflow YAML lives in the repo. |
| [Buildkite](https://buildkite.com) | A hosted control plane, a native macOS agent, and a free tier with self-hosted agents. | Pipelines are still defined per repo. Home deploys would depend on a SaaS. |
| [Komodo](https://komo.do) | "Periphery" agents on each box, deploy on pull. | Containers first. Running native services on macOS is unverified. |
| [Coolify](https://coolify.io) / [Dokploy](https://dokploy.com) | Polished, with PR previews. | Linux and containers only. |
| [Woodpecker CI](https://woodpecker-ci.org) | Self-hosted and light. Fork PRs need approval by default since v3. | The local (non-container) backend is marked unstable. |

## Also looked at

- [Dokku](https://dokku.com): Heroku-style git push to a single Linux host.
- [doco-cd](https://github.com/kimdre/doco-cd): GitOps for docker compose.
- [Portainer](https://www.portainer.io): container management UI with GitOps stacks.
- [Kamal](https://kamal-deploy.org): zero-downtime Docker deploys over SSH, driven from your laptop.
- dployr (launchd and systemd units), [autodeploy](https://github.com/btschwartz12/autodeploy), Beacon: small single-host projects.
- [dockrune](https://awesome.ecosyste.ms/projects/github.com%2Fejfox%2Fdockrune): a push-to-deploy daemon from GitHub to a Docker VPS.
- [felipecsl/hl](https://awesome.ecosyste.ms/projects/github.com%2Ffelipecsl%2Fhl): a deploy daemon run by a git post-receive hook. Note that its name clashes with our placeholder CLI name.

## How people do it today

The usual homelab recipe is a GitHub Actions job that builds the image and pushes it to GHCR on hosted runners. A second job on a self-hosted runner then runs `docker compose up` on the target. Examples:
- [Home server GitOps-lite](https://dev.to/nckslvrmn/home-server-gitops-lite-on-nothing-but-github-and-docker-19lo)
- [Deploying private GitHub projects to local servers](https://blog.tymscar.com/posts/privategithubcicd)
- [Automated home server deployments](https://pcsalt-blog.pages.dev/homelab/home-server-automated-deployments-github-actions/)
- [Gitea Actions in a homelab](https://homelab-guide.pages.dev/homelab-cicd-gitea-actions)

This works for private repos, but it puts a runner within reach of public-repo fork PRs, and each repo carries its own copy of the deploy steps.

## What we take

- From **Actions**: templates as reusable units, and commit statuses as the UI.
- From **Komodo and Buildkite**: agents that pull work and need no inbound ports.
- From **classic release scripts** (Capistrano-style): release directories, a smoke test before swap, a `current` symlink, and rollback.
- From **Vercel**: main is the only trust boundary, and deploys happen with no extra ceremony.
