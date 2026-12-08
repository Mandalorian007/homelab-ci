# Production image for the homelab-ci control plane (Next.js standalone).
# Build context: apps/web. Used by deploy/compose.yml.
#
#   docker build -t homelab-ci-web apps/web
#
# The same image runs the web app (default command) and the one-shot
# database migration (`node migrate/migrate.mjs`).

ARG NODE_VERSION=22

FROM node:${NODE_VERSION}-slim AS base
ENV PNPM_HOME=/pnpm \
    PATH=/pnpm:$PATH \
    COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    NEXT_TELEMETRY_DISABLED=1
RUN corepack enable
WORKDIR /app

# ---- dependencies ----------------------------------------------------------
FROM base AS deps
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile

# ---- build -----------------------------------------------------------------
FROM base AS build
COPY --from=deps /app/node_modules ./node_modules
COPY . .
# Better Auth refuses to initialise without a secret in production, and the
# build imports the auth module. This placeholder exists only in this build
# stage; the real secret comes from the runtime environment.
RUN BETTER_AUTH_SECRET=build-only-placeholder-not-used-at-runtime-0000 pnpm build
# Migration bundle: drizzle-orm's migrator, the postgres driver and the SQL.
# drizzle-kit isn't needed (and isn't in the standalone output).
RUN mkdir -p /out/migrate/node_modules \
 && cp -rL node_modules/drizzle-orm node_modules/postgres /out/migrate/node_modules/ \
 && cp -r drizzle /out/migrate/drizzle \
 && cp scripts/migrate.mjs /out/migrate/migrate.mjs

# ---- runtime ---------------------------------------------------------------
FROM node:${NODE_VERSION}-slim AS runner
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0
WORKDIR /app

COPY --from=build --chown=node:node /app/.next/standalone ./
COPY --from=build --chown=node:node /app/.next/static ./.next/static
COPY --from=build --chown=node:node /app/public ./public
COPY --from=build --chown=node:node /out/migrate ./migrate

# The official node image ships an unprivileged `node` user (uid 1000).
USER node
EXPOSE 3000

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD ["node", "-e", "fetch('http://127.0.0.1:3000/api/v1/health').then(r=>process.exit(r.ok?0:1),()=>process.exit(1))"]

CMD ["node", "server.js"]
