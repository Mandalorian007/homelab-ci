import Link from "next/link"
import { ChevronRightIcon } from "lucide-react"

import { ShortSha } from "@/components/short-sha"
import { DeployStatusBadge } from "@/components/status"
import { Duration, RelativeTime } from "@/components/time"
import { Card } from "@/components/ui/card"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type { DeployView } from "@/lib/types"

const TRIGGER_LABEL: Record<DeployView["trigger"], string> = {
  push: "Push",
  redeploy: "Redeploy",
  rollback: "Rollback",
}

export function DeployHistory({ deploys }: { deploys: DeployView[] }) {
  if (deploys.length === 0) {
    return (
      <Card className="items-center p-8 text-sm text-muted-foreground">
        No deploys yet. The next push to main will start one.
      </Card>
    )
  }

  return (
    <>
      <Card className="hidden gap-0 py-0 md:flex">
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-4">Deploy</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Commit</TableHead>
              <TableHead>Device</TableHead>
              <TableHead>Duration</TableHead>
              <TableHead className="pr-4 text-right">Started</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {deploys.map((d) => (
              <TableRow key={d.id} className="relative">
                <TableCell className="pl-4">
                  <Link
                    href={`/deploys/${d.id}`}
                    className="font-medium tabular-nums after:absolute after:inset-0"
                  >
                    #{d.id}
                  </Link>
                  <div className="text-xs text-muted-foreground">{TRIGGER_LABEL[d.trigger]}</div>
                </TableCell>
                <TableCell>
                  <DeployStatusBadge status={d.status} history />
                </TableCell>
                <TableCell className="max-w-xs">
                  <div className="flex items-baseline gap-2">
                    <ShortSha sha={d.sha} />
                    <span className="truncate">{d.commitMessage ?? TRIGGER_LABEL[d.trigger]}</span>
                  </div>
                  {d.commitAuthor && <div className="text-xs text-muted-foreground">@{d.commitAuthor}</div>}
                </TableCell>
                <TableCell>{d.device?.name ?? <span className="text-muted-foreground">—</span>}</TableCell>
                <TableCell className="text-muted-foreground">
                  <Duration start={d.startedAt} end={d.finishedAt} />
                </TableCell>
                <TableCell className="pr-4 text-right text-muted-foreground">
                  <RelativeTime value={d.createdAt} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>

      <ul className="grid gap-3 md:hidden">
        {deploys.map((d) => (
          <li key={d.id}>
            <Link
              href={`/deploys/${d.id}`}
              className="flex items-center gap-3 rounded-xl bg-card p-4 ring-1 ring-foreground/10 transition-colors hover:bg-muted/50"
            >
              <div className="min-w-0 flex-1 space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium tabular-nums">#{d.id}</span>
                  <DeployStatusBadge status={d.status} history />
                </div>
                <p className="truncate text-sm">{d.commitMessage ?? TRIGGER_LABEL[d.trigger]}</p>
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                  <ShortSha sha={d.sha} className="text-xs" />
                  {d.commitAuthor && (
                    <>
                      <span aria-hidden>·</span>
                      <span>@{d.commitAuthor}</span>
                    </>
                  )}
                  <span aria-hidden>·</span>
                  <RelativeTime value={d.createdAt} />
                </div>
              </div>
              <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground" />
            </Link>
          </li>
        ))}
      </ul>
    </>
  )
}
