"use client"

import { DeviceStatusBadge, StatusDot } from "@/components/status"
import { useNow } from "@/components/time"
import { DEVICE_ONLINE_WINDOW_MS } from "@/lib/types"

function isOnline(lastSeenAt: string | null, now: number) {
  return !!lastSeenAt && now - new Date(lastSeenAt).getTime() < DEVICE_ONLINE_WINDOW_MS
}

/** Online if the last heartbeat was under 60 s ago. Re-evaluated every 10 s. */
export function DeviceOnlineBadge({ lastSeenAt }: { lastSeenAt: string | null }) {
  const now = useNow(10_000)
  return <DeviceStatusBadge online={isOnline(lastSeenAt, now)} />
}

export function DeviceOnlineDot({ lastSeenAt }: { lastSeenAt: string | null }) {
  const now = useNow(10_000)
  return <StatusDot status={isOnline(lastSeenAt, now) ? "online" : "offline"} />
}
