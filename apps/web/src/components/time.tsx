"use client"

import * as React from "react"

import { durationBetween, formatDateTime, formatDuration, formatRelative } from "@/lib/format"
import { cn } from "@/lib/utils"

/** Current time, re-read every `intervalMs` so relative labels stay fresh. */
export function useNow(intervalMs = 30_000) {
  const [now, setNow] = React.useState(() => Date.now())
  React.useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), intervalMs)
    return () => clearInterval(t)
  }, [intervalMs])
  return now
}

/** "3m ago", with the full date in a tooltip-style title. */
export function RelativeTime({ value, className }: { value: string; className?: string }) {
  const now = useNow()
  return (
    <time
      dateTime={value}
      title={formatDateTime(value)}
      className={cn("whitespace-nowrap", className)}
      suppressHydrationWarning
    >
      {formatRelative(value, now)}
    </time>
  )
}

/** Elapsed time between two instants; ticks every second while `end` is null. */
export function Duration({
  start,
  end,
  className,
}: {
  start: string | null
  end: string | null
  className?: string
}) {
  const now = useNow(end ? 60_000 : 1_000)
  return (
    <span className={cn("tabular-nums", className)} suppressHydrationWarning>
      {formatDuration(durationBetween(start, end, now))}
    </span>
  )
}
