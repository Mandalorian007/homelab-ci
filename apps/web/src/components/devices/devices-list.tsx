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
import type { DeviceView } from "@/lib/types"
import { DeviceOnlineBadge, DeviceOnlineDot } from "./device-online"

function Labels({ labels }: { labels: string[] }) {
  if (labels.length === 0) return <span className="text-muted-foreground">—</span>
  return (
    <div className="flex flex-wrap gap-1">
      {labels.map((l) => (
        <Badge key={l} variant="secondary" className="font-mono text-[11px] font-normal">
          {l}
        </Badge>
      ))}
    </div>
  )
}

function LastSeen({ value }: { value: string | null }) {
  return value ? <RelativeTime value={value} /> : <span>Never</span>
}

export function DevicesList({ devices, showAccount }: { devices: DeviceView[]; showAccount: boolean }) {
  return (
    <>
      <Card className="hidden gap-0 py-0 md:flex">
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-4">Device</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Labels</TableHead>
              <TableHead>Platform</TableHead>
              <TableHead>Agent</TableHead>
              {showAccount && <TableHead>Account</TableHead>}
              <TableHead className="pr-4 text-right">Last seen</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {devices.map((d) => (
              <TableRow key={d.id}>
                <TableCell className="pl-4 font-medium">{d.name}</TableCell>
                <TableCell>
                  <DeviceOnlineBadge lastSeenAt={d.lastSeenAt} />
                </TableCell>
                <TableCell>
                  <Labels labels={d.labels} />
                </TableCell>
                <TableCell className="font-mono text-xs">{d.platform ?? "—"}</TableCell>
                <TableCell className="font-mono text-xs">{d.agentVersion ? `v${d.agentVersion}` : "—"}</TableCell>
                {showAccount && <TableCell>{d.installationLogin}</TableCell>}
                <TableCell className="pr-4 text-right text-muted-foreground">
                  <LastSeen value={d.lastSeenAt} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>

      <ul className="grid gap-3 md:hidden">
        {devices.map((d) => (
          <li key={d.id} className="space-y-3 rounded-xl bg-card p-4 ring-1 ring-foreground/10">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2.5">
                <DeviceOnlineDot lastSeenAt={d.lastSeenAt} />
                <span className="font-medium">{d.name}</span>
              </div>
              <span className="text-xs text-muted-foreground">
                <LastSeen value={d.lastSeenAt} />
              </span>
            </div>
            <Labels labels={d.labels} />
            <div className="flex flex-wrap gap-x-2 text-xs text-muted-foreground">
              <span className="font-mono">{d.platform ?? "unknown platform"}</span>
              {d.agentVersion && (
                <>
                  <span aria-hidden>·</span>
                  <span className="font-mono">hl v{d.agentVersion}</span>
                </>
              )}
              {showAccount && (
                <>
                  <span aria-hidden>·</span>
                  <span>{d.installationLogin}</span>
                </>
              )}
            </div>
          </li>
        ))}
      </ul>
    </>
  )
}
