# Deploying the control plane

`deploy/compose.yml` runs the homelab-ci control plane on one Docker host:

| Service | What it does |
| --- | --- |
| `db` | Postgres 17. Data in the `pgdata` volume. No host port. |
| `migrate` | One-shot: applies the database migrations, then exits. |
| `web` | The Next.js app on port 3000 inside the Compose network. No host port. Starts after `migrate` succeeds. |
| `tailscale` | Joins your tailnet as its own node. Serves the app on `:443` (tailnet only) and funnels **only** `/api/v1/webhooks/github` on `:8443` (public). |

The image is built from `apps/web/Dockerfile` (Node 22, runs as the unprivileged `node` user, works on arm64 and amd64). The Compose project name is fixed to `homelab-ci`, so containers are named `homelab-ci-<service>-1`.

## Configuration

Compose reads every value from the process environment, or from `deploy/.env` (copy `deploy/.env.example`). A missing required value stops Compose with a message naming it.

| Variable | Required | Notes |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | Yes | Letters and digits only (it goes into a URL). `openssl rand -hex 32`. `DATABASE_URL` is built from it. |
| `BETTER_AUTH_SECRET` | Yes | `openssl rand -base64 32`. |
| `BETTER_AUTH_URL` | Yes | `https://<ts-hostname>.<tailnet>.ts.net`, no trailing slash. |
| `GITHUB_APP_ID`, `GITHUB_APP_PRIVATE_KEY`, `GITHUB_APP_CLIENT_ID`, `GITHUB_APP_CLIENT_SECRET`, `GITHUB_WEBHOOK_SECRET` | Yes | From your GitHub App. The private key may use `\n` for newlines. |
| `GITHUB_APP_SLUG`, `HOMELAB_ALLOWED_ACCOUNTS` | No | See the [self-hosting docs](../apps/web/content/docs/self-hosting.mdx). |
| `TS_HOSTNAME` | No | The tailnet node name. Default `homelab-ci`. |
| `TS_AUTHKEY` | No | A Tailscale auth key. Without one, log in interactively (below). |
| `TS_EXTRA_ARGS` | No | Extra `tailscale up` flags, for example `--advertise-tags=tag:homelab-ci`. |

## First start

From the repo root, with the values in Infisical:

```bash
infisical run --projectId <project-id> --env prod --path /apps/web -- \
  docker compose -f deploy/compose.yml up -d --build
```

Or with `deploy/.env` filled in:

```bash
docker compose -f deploy/compose.yml up -d --build
```

### Log in to Tailscale

**Interactive (no auth key).** Watch the sidecar's logs and open the login URL it prints:

```bash
docker logs -f homelab-ci-tailscale-1
# ... To authenticate, visit: https://login.tailscale.com/a/<code>
```

Be quick: the sidecar gives up waiting after about a minute, restarts, and prints a **new** URL, so an older link stops working. Sign in to Tailscale in your browser first, then take the newest URL (`docker exec homelab-ci-tailscale-1 tailscale status` prints it) and approve it right away.

The node is then owned by the account that logged in. Its state lives in the `tailscale-state` volume, so you only do this once.

**Auth key.** Create an auth key in the Tailscale admin console (optionally for a tag such as `tag:homelab-ci`), and set `TS_AUTHKEY` (plus `TS_EXTRA_ARGS=--advertise-tags=tag:homelab-ci` for a tagged key) before the first start. The key is only used to join; after that the node uses its saved state.

### Allow Funnel

Funnel needs, in your tailnet:

- MagicDNS and HTTPS certificates turned on (admin console, **DNS**).
- The `funnel` node attribute for this node, in the tailnet policy file. New tailnets grant it to `autogroup:member`, which covers an interactively logged-in node. For a tagged node, add the tag:

```json
{
  "tagOwners": { "tag:homelab-ci": ["autogroup:admin"] },
  "nodeAttrs": [
    { "target": ["tag:homelab-ci"], "attr": ["funnel"] }
  ]
}
```

Without the attribute, the tailnet-only `:443` still works; only the public webhook on `:8443` is refused.

### What `tailscale/serve.json` does

- `:443`: tailnet-only HTTPS, every path proxied to `http://web:3000`. This is the web UI, the API for `hl` and agents, and the GitHub sign-in callback.
- `:8443`: Funnel (public), with a single handler mounted at `/api/v1/webhooks/github` and proxied to `http://web:3000/api/v1/webhooks/github`. Tailscale strips the mount point and appends the rest to the proxy path, so the app receives exactly `/api/v1/webhooks/github`. Any other path on `:8443` gets a 404 from Tailscale and never reaches the app.
- `${TS_CERT_DOMAIN}` is replaced by the container with the node's full name.

Tailscale passes the original `Host` and sets `X-Forwarded-Proto: https` and `X-Forwarded-Host`. The app builds its OAuth callback and check-run links from `BETTER_AUTH_URL`, so set that to the `https://<ts-hostname>.<tailnet>.ts.net` URL.

### Point GitHub at it

| GitHub App setting | Value |
| --- | --- |
| Homepage URL | `https://<ts-hostname>.<tailnet>.ts.net` |
| Callback URL | `https://<ts-hostname>.<tailnet>.ts.net/api/auth/callback/github` |
| Webhook URL | `https://<ts-hostname>.<tailnet>.ts.net:8443/api/v1/webhooks/github` |

Check it from a device on the tailnet:

```bash
curl https://<ts-hostname>.<tailnet>.ts.net/api/v1/health
```

Then redeliver a webhook from the App's **Advanced → Recent deliveries** page. A `2xx` means Funnel reaches the app.

## Upgrades

```bash
git pull
infisical run --projectId <project-id> --env prod --path /apps/web -- \
  docker compose -f deploy/compose.yml up -d --build
```

`migrate` runs again before the new `web` starts. Back up first (below).

## Backups

The database holds users, installations, devices and deploy history. Secrets aren't in it.

```bash
docker exec homelab-ci-db-1 pg_dump -U homelab homelab > homelab-$(date +%F).sql
```

Restore into a fresh stack (start `db` only, then load the dump, then bring up the rest):

```bash
docker exec -i homelab-ci-db-1 psql -U homelab homelab < homelab-<date>.sql
```

## Logs and status

```bash
docker logs -f homelab-ci-web-1
docker logs homelab-ci-migrate-1
docker logs -f homelab-ci-tailscale-1
docker ps --filter label=com.docker.compose.project=homelab-ci
```

`docker compose -f deploy/compose.yml ...` commands also work, but need the same environment as `up` (run them under `infisical run`, or keep `deploy/.env`), because Compose checks the required values on every command.

## Stop

```bash
docker compose -f deploy/compose.yml down      # keeps the volumes
```

`down -v` also deletes the database and the Tailscale node state. Don't, unless you mean it.
