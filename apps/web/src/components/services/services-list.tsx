import Link from "next/link"
import { ChevronRightIcon, LockIcon } from "lucide-react"

import { ShortSha } from "@/components/short-sha"
import { DeployStatusBadge, StatusDot } from "@/components/status"
import { RelativeTime } from "@/components/time"
import { Badge } from "@/components/ui/badge"
import { Card } from "@/components/ui/card"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type { ServiceView } from "@/lib/types"

function serviceHref(s: ServiceView) {
  return `/services/${s.owner}/${s.name}`
}

function deviceName(s: ServiceView) {
  return s.latestDeploy?.device?.name ?? s.target
}

export function TemplateBadge({ template }: { template: string }) {
  return (
    <Badge variant="outline" className="font-mono text-[11px] font-normal">
      {template}
    </Badge>
  )
}

function NeverDeployed() {
  return <span className="text-xs text-muted-foreground">Never deployed</span>
}

export function ServicesList({ services }: { services: ServiceView[] }) {
  return (
    <>
      {/* Desktop: table */}
      <Card className="hidden gap-0 py-0 md:flex">
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="w-8 pl-4" />
              <TableHead>Service</TableHead>
              <TableHead>Template</TableHead>
              <TableHead>Device</TableHead>
              <TableHead>Version</TableHead>
              <TableHead>State</TableHead>
              <TableHead className="pr-4 text-right">Age</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {services.map((s) => (
              <TableRow key={s.fullName} className="relative">
                <TableCell className="pl-4">
                  <StatusDot status={s.latestDeploy?.status ?? "none"} />
                </TableCell>
                <TableCell>
                  <Link
                    href={serviceHref(s)}
                    className="font-medium after:absolute after:inset-0 focus-visible:outline-none"
                  >
                    {s.name}
                  </Link>
                  <div className="flex items-center gap-1 text-xs text-muted-foreground">
                    {s.owner}
                    {s.private && <LockIcon className="size-3" aria-label="Private" />}
                  </div>
                </TableCell>
                <TableCell>
                  <TemplateBadge template={s.template} />
                </TableCell>
                <TableCell>{deviceName(s)}</TableCell>
                <TableCell>
                  <ShortSha sha={s.currentDeploy?.sha} />
                </TableCell>
                <TableCell>
                  {s.latestDeploy ? (
                    <DeployStatusBadge status={s.latestDeploy.status} />
                  ) : (
                    <NeverDeployed />
                  )}
                </TableCell>
                <TableCell className="pr-4 text-right text-muted-foreground">
                  {s.latestDeploy ? <RelativeTime value={s.latestDeploy.createdAt} /> : "—"}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>

      {/* Mobile: cards */}
      <ul className="grid gap-3 md:hidden">
        {services.map((s) => (
          <li key={s.fullName}>
            <Link
              href={serviceHref(s)}
              className="flex items-center gap-3 rounded-xl bg-card p-4 text-card-foreground ring-1 ring-foreground/10 transition-colors hover:bg-muted/50"
            >
              <StatusDot status={s.latestDeploy?.status ?? "none"} />
              <div className="min-w-0 flex-1 space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate font-medium">{s.name}</span>
                  {s.latestDeploy ? (
                    <DeployStatusBadge status={s.latestDeploy.status} />
                  ) : (
                    <NeverDeployed />
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                  <TemplateBadge template={s.template} />
                  <span>{deviceName(s)}</span>
                  <span aria-hidden>·</span>
                  <ShortSha sha={s.currentDeploy?.sha} className="text-xs" />
                  {s.latestDeploy && (
                    <>
                      <span aria-hidden>·</span>
                      <RelativeTime value={s.latestDeploy.createdAt} />
                    </>
                  )}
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
