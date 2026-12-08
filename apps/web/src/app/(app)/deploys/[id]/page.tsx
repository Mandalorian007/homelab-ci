import type { Metadata } from "next"
import Link from "next/link"
import { notFound } from "next/navigation"
import { Suspense } from "react"
import { AlertTriangleIcon, ArrowLeftIcon } from "lucide-react"

import { LogViewer } from "@/components/deploys/log-viewer"
import { StepTimeline } from "@/components/deploys/step-timeline"
import { DetailGrid, Muted } from "@/components/detail-grid"
import { CardSkeleton } from "@/components/list-skeleton"
import { ShortSha } from "@/components/short-sha"
import { DeployStatusBadge } from "@/components/status"
import { Duration, RelativeTime } from "@/components/time"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Card, CardContent } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { getDeploy, getDeployLogs } from "@/lib/data"
import { splitRepo } from "@/lib/types"

export async function generateMetadata({ params }: PageProps<"/deploys/[id]">): Promise<Metadata> {
  const { id } = await params
  return { title: `Deploy #${id}` }
}

export default function DeployPage({ params }: PageProps<"/deploys/[id]">) {
  return (
    <Suspense fallback={<DeploySkeleton />}>
      <DeployDetail params={params} />
    </Suspense>
  )
}

const TRIGGER_LABEL = { push: "Push to main", redeploy: "Redeploy", rollback: "Rollback" } as const

async function DeployDetail({ params }: Pick<PageProps<"/deploys/[id]">, "params">) {
  const { id: raw } = await params
  const id = Number(raw)
  if (!Number.isSafeInteger(id) || id <= 0) notFound()

  const [deploy, logs] = await Promise.all([getDeploy(id), getDeployLogs(id)])
  if (!deploy) notFound()

  const repo = splitRepo(deploy.repo)
  const serviceHref = `/services/${repo.owner}/${repo.name}`

  return (
    <div className="space-y-6">
      <div className="space-y-3">
        <Link
          href={serviceHref}
          className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeftIcon className="size-3.5" />
          {repo.name}
        </Link>
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">Deploy #{deploy.id}</h1>
          <DeployStatusBadge status={deploy.status} history />
        </div>
        <p className="text-sm">
          <ShortSha sha={deploy.sha} repo={deploy.repo} className="mr-2" />
          <span className="text-foreground">{deploy.commitMessage ?? TRIGGER_LABEL[deploy.trigger]}</span>{" "}
          {deploy.commitAuthor && <Muted>by @{deploy.commitAuthor}</Muted>}
        </p>
      </div>

      <Card>
        <CardContent>
          <DetailGrid
            items={[
              { label: "Device", value: deploy.device?.name ?? <Muted>Waiting for {deploy.target}</Muted> },
              { label: "Template", value: <span className="font-mono">{deploy.template}</span> },
              {
                label: "Duration",
                value: deploy.startedAt ? (
                  <Duration start={deploy.startedAt} end={deploy.finishedAt} />
                ) : (
                  <Muted>—</Muted>
                ),
              },
              { label: "Started", value: <RelativeTime value={deploy.startedAt ?? deploy.createdAt} /> },
              { label: "Trigger", value: TRIGGER_LABEL[deploy.trigger] + (deploy.triggeredBy ? ` by @${deploy.triggeredBy}` : "") },
              { label: "Target", value: <span className="font-mono">{deploy.target}</span> },
              {
                label: "Previous version",
                value: deploy.previousSha ? (
                  <ShortSha sha={deploy.previousSha} repo={deploy.repo} />
                ) : (
                  <Muted>None</Muted>
                ),
              },
              { label: "Branch", value: <span className="font-mono">{deploy.ref.replace("refs/heads/", "")}</span> },
            ]}
          />
        </CardContent>
      </Card>

      {deploy.error && (
        <Alert variant="destructive">
          <AlertTriangleIcon />
          <AlertTitle>{deploy.status === "rolled_back" ? "Deploy failed and was rolled back" : "Deploy failed"}</AlertTitle>
          <AlertDescription>{deploy.error}</AlertDescription>
        </Alert>
      )}

      <Card>
        <CardContent>
          <StepTimeline steps={deploy.steps} />
        </CardContent>
      </Card>

      <LogViewer
        // Remount when the deploy changes status server-side (e.g. after refresh).
        key={`${deploy.id}`}
        deployId={deploy.id}
        initialLines={logs?.lines ?? []}
        initialDone={logs?.done ?? false}
        status={deploy.status}
      />
    </div>
  )
}

function DeploySkeleton() {
  return (
    <div className="space-y-6">
      <div className="space-y-3">
        <Skeleton className="h-4 w-28" />
        <Skeleton className="h-7 w-44" />
        <Skeleton className="h-4 w-80 max-w-full" />
      </div>
      <CardSkeleton lines={2} />
      <CardSkeleton lines={1} />
      <Skeleton className="h-72 w-full rounded-xl" />
    </div>
  )
}
