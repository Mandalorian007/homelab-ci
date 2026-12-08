"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import { ArrowDownToLineIcon } from "lucide-react"

import { CopyButton } from "@/components/copy-button"
import { Button } from "@/components/ui/button"
import { fetchDeployLogs } from "@/lib/actions"
import { formatLogTime } from "@/lib/format"
import type { DeployLogLine, DeployStatus } from "@/lib/types"
import { cn } from "@/lib/utils"

const POLL_MS = 2000
/** While lines are arriving, refresh the server-rendered header and steps at most this often. */
const REFRESH_MS = 10_000

/**
 * Deploy logs. Until the server reports the log `done` (the deploy finished
 * and every line has been read), polls GET /deploys/{id}/logs?after=<last id>
 * every 2 s and appends new lines. Lines arrive already masked by the agent
 * and are rendered as-is.
 */
export function LogViewer({
  deployId,
  initialLines,
  initialDone,
  status,
}: {
  deployId: number
  initialLines: DeployLogLine[]
  initialDone: boolean
  /** The deploy's status from the last server render. */
  status: DeployStatus
}) {
  const router = useRouter()
  const [lines, setLines] = React.useState(initialLines)
  const [done, setDone] = React.useState(initialDone)
  const [follow, setFollow] = React.useState(true)
  const [pollError, setPollError] = React.useState<string | null>(null)
  const scrollRef = React.useRef<HTMLDivElement>(null)
  const lastRefresh = React.useRef(0)
  const lastId = lines.at(-1)?.id ?? 0
  const active = !done

  // Poll while active. Each tick schedules the next after the previous
  // response, so slow responses never overlap.
  const [tick, setTick] = React.useState(0)

  React.useEffect(() => {
    if (!active) return
    let cancelled = false
    const t = setTimeout(async () => {
      try {
        const page = await fetchDeployLogs(deployId, lastId)
        if (cancelled) return
        setPollError(null)
        if (page.lines.length) {
          setLines((prev) => {
            const last = prev.at(-1)?.id ?? 0
            return [...prev, ...page.lines.filter((l) => l.id > last)]
          })
        }
        // Header, steps and history come from the server: refresh them when
        // the deploy finishes, and now and then while it makes progress.
        const now = Date.now()
        if (page.done || (page.lines.length && now - lastRefresh.current > REFRESH_MS)) {
          lastRefresh.current = now
          router.refresh()
        }
        if (page.done) setDone(true)
      } catch (e) {
        if (!cancelled) setPollError(e instanceof Error ? e.message : "Couldn't load new log lines")
      } finally {
        if (!cancelled) setTick((n) => n + 1)
      }
    }, POLL_MS)
    return () => {
      cancelled = true
      clearTimeout(t)
    }
  }, [active, deployId, router, tick, lastId])

  React.useEffect(() => {
    const el = scrollRef.current
    if (follow && el) el.scrollTop = el.scrollHeight
  }, [lines, follow])

  function onScroll() {
    const el = scrollRef.current
    if (!el) return
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24
    if (atBottom !== follow) setFollow(atBottom)
  }

  const text = React.useMemo(
    () => lines.map((l) => `${formatLogTime(l.ts)} ${l.line}`).join("\n"),
    [lines]
  )

  return (
    <div className="overflow-hidden rounded-xl bg-card ring-1 ring-foreground/10">
      <div className="flex items-center gap-2 border-b px-4 py-2">
        <h2 className="text-sm font-medium">Logs</h2>
        {active ? (
          <span className="inline-flex items-center gap-1.5 text-xs text-info">
            <span className="relative flex size-1.5">
              <span className="absolute inline-flex size-full animate-ping rounded-full bg-info opacity-75" />
              <span className="relative inline-flex size-1.5 rounded-full bg-info" />
            </span>
            Live
          </span>
        ) : (
          <span className="text-xs text-muted-foreground tabular-nums">{lines.length} lines</span>
        )}
        {pollError && <span className="truncate text-xs text-destructive">{pollError}. Retrying…</span>}
        <div className="ml-auto flex items-center gap-1">
          {!follow && (
            <Button variant="ghost" size="sm" onClick={() => setFollow(true)}>
              <ArrowDownToLineIcon />
              Follow
            </Button>
          )}
          <CopyButton value={text} label="Copy logs" />
        </div>
      </div>
      <div
        ref={scrollRef}
        onScroll={onScroll}
        className="max-h-[32rem] min-h-40 overflow-auto bg-muted/30 py-2 font-mono text-xs leading-5"
        role="log"
        aria-live={active ? "polite" : "off"}
      >
        {lines.length === 0 ? (
          <p className="px-4 py-6 text-center font-sans text-sm text-muted-foreground">
            {status === "queued"
              ? "Waiting for a device to pick up this deploy…"
              : "No log output."}
          </p>
        ) : (
          <table className="w-full border-collapse">
            <tbody>
              {lines.map((l) => (
                <tr key={l.id} className="align-top hover:bg-muted/60">
                  <td className="w-0 py-0 pr-3 pl-4 whitespace-nowrap text-muted-foreground/70 tabular-nums select-none">
                    {formatLogTime(l.ts)}
                  </td>
                  <td
                    className={cn(
                      "py-0 pr-4 break-all whitespace-pre-wrap",
                      l.stream === "stderr" && "text-destructive",
                      l.stream === "system" && "font-semibold text-foreground"
                    )}
                  >
                    {l.line}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}
