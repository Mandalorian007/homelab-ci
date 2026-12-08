import type { Metadata } from "next"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { LockIcon } from "lucide-react"

import { GitHubIcon } from "@/components/brand"
import { DeployHistory } from "@/components/deploys/deploy-history"
import { DetailGrid, Muted } from "@/components/detail-grid"
import { CardSkeleton, ListSkeleton } from "@/components/list-skeleton"
import { PageHeader } from "@/components/page-header"
import { ServiceActions } from "@/components/services/service-actions"
import { TemplateBadge } from "@/components/services/services-list"
import { ShortSha } from "@/components/short-sha"
import { DeployStatusBadge } from "@/components/status"
import { RelativeTime } from "@/components/time"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { getService } from "@/lib/data"
import { defaultComposeProject } from "@/server/config/homelab-yml"

export async function generateMetadata({
  params,
}: PageProps<"/services/[owner]/[repo]">): Promise<Metadata> {
  const { repo } = await params
  return { title: repo }
}

export default function ServicePage({ params }: PageProps<"/services/[owner]/[repo]">) {
  return (
    <Suspense fallback={<ServiceSkeleton />}>
      <ServiceDetail params={params} />
    </Suspense>
  )
}

async function ServiceDetail({ params }: Pick<PageProps<"/services/[owner]/[repo]">, "params">) {
  const { owner, repo } = await params
  const service = await getService(owner, repo)
  if (!service) notFound()

  const { config, latestDeploy } = service
  const currentSha = service.currentDeploy?.sha ?? null
  const rollbackTargets = service.deploys
    .filter((d) => d.status === "succeeded" && d.sha !== currentSha)
    .map((d) => ({ id: d.id, sha: d.sha, message: d.commitMessage ?? "" }))
    .filter((t, i, all) => all.findIndex((o) => o.sha === t.sha) === i)

  return (
    <div className="space-y-6">
      <PageHeader
        title={
          <span className="flex items-center gap-2">
            <span className="truncate">{service.name}</span>
            {service.private && <LockIcon className="size-4 shrink-0 text-muted-foreground" aria-label="Private" />}
          </span>
        }
        description={
          <span className="flex flex-wrap items-center gap-2">
            <span>{service.fullName}</span>
            <TemplateBadge template={config.template} />
          </span>
        }
        actions={
          <>
            <Button
              variant="ghost"
              size="icon"
              aria-label="Open on GitHub"
              title="Open on GitHub"
              nativeButton={false}
              render={<a href={`https://github.com/${service.fullName}`} target="_blank" rel="noreferrer" />}
            >
              <GitHubIcon />
            </Button>
            <ServiceActions
              owner={service.owner}
              repo={service.name}
              canPush={service.canDeploy}
              currentSha={currentSha}
              rollbackTargets={rollbackTargets}
            />
          </>
        }
      />

      <Card>
        <CardContent>
          <DetailGrid
            items={[
              {
                label: "State",
                value: latestDeploy ? <DeployStatusBadge status={latestDeploy.status} /> : <Muted>Never deployed</Muted>,
              },
              {
                label: "Running version",
                value: currentSha ? (
                  <ShortSha sha={currentSha} repo={service.fullName} />
                ) : (
                  <Muted>—</Muted>
                ),
              },
              { label: "Device", value: latestDeploy?.device?.name ?? <Muted>—</Muted> },
              {
                label: "Last deploy",
                value: latestDeploy ? <RelativeTime value={latestDeploy.createdAt} /> : <Muted>—</Muted>,
              },
            ]}
          />
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-sm">Configuration</CardTitle>
          <p className="text-xs text-muted-foreground">
            From <code className="font-mono">.homelab.yml</code> on {service.defaultBranch}
          </p>
        </CardHeader>
        <CardContent>
          <DetailGrid
            items={[
              { label: "Template", value: <span className="font-mono">{config.template}</span> },
              { label: "Target", value: <span className="font-mono">{config.target}</span> },
              { label: "Secrets", value: config.env ? <span className="font-mono">infisical:{config.env.path === "/" ? "" : config.env.path}/{config.env.environment}</span> : <Muted>None</Muted> },
              {
                label: "Health check",
                value: config.health ? (
                  <span className="font-mono">{config.health}</span>
                ) : (
                  <Muted>
                    {config.template === "native"
                      ? "None"
                      : config.template === "compose"
                        ? "docker compose up --wait"
                        : "Container still running after 20s"}
                  </Muted>
                ),
              },
              ...(config.template === "native"
                ? [
                    { label: "Deploy command", value: <span className="font-mono">{config.deploy ?? "deploy.sh"}</span> },
                    {
                      label: "Rollback command",
                      value: config.rollback ? <span className="font-mono">{config.rollback}</span> : <Muted>None</Muted>,
                    },
                  ]
                : []),
              ...(config.template === "compose"
                ? [
                    {
                      label: "Compose file",
                      value: config.file ? <span className="font-mono">{config.file}</span> : <Muted>Default (compose.yml, docker-compose.yml, …)</Muted>,
                    },
                    {
                      label: "Project",
                      value: <span className="font-mono">{config.project ?? defaultComposeProject(service.name)}</span>,
                    },
                    ...(config.env_files && Object.keys(config.env_files).length
                      ? [
                          {
                            label: "Env files",
                            value: <span className="font-mono">{Object.keys(config.env_files).join(", ")}</span>,
                          },
                        ]
                      : []),
                  ]
                : []),
              ...(config.ports?.length
                ? [{ label: "Ports", value: <span className="font-mono">{config.ports.join(", ")}</span> }]
                : []),
              ...(config.volumes?.length
                ? [{ label: "Volumes", value: <span className="font-mono">{config.volumes.join(", ")}</span> }]
                : []),
            ]}
          />
        </CardContent>
      </Card>

      <section className="space-y-3">
        <h2 className="text-base font-semibold">Deploy history</h2>
        <DeployHistory deploys={service.deploys} />
      </section>
    </div>
  )
}

function ServiceSkeleton() {
  return (
    <div className="space-y-6">
      <div className="flex items-start justify-between gap-4">
        <div className="space-y-2">
          <Skeleton className="h-7 w-48" />
          <Skeleton className="h-4 w-36" />
        </div>
        <div className="hidden gap-2 sm:flex">
          <Skeleton className="h-8 w-28" />
          <Skeleton className="h-8 w-28" />
        </div>
      </div>
      <CardSkeleton lines={2} />
      <CardSkeleton lines={2} />
      <ListSkeleton rows={3} columns={6} />
    </div>
  )
}
