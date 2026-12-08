import {
  CheckIcon,
  CircleDashedIcon,
  CircleIcon,
  LoaderCircleIcon,
  MinusIcon,
  Undo2Icon,
  XIcon,
} from "lucide-react"

import { cn } from "@/lib/utils"
import type { DeployStatus, StepStatus } from "@/lib/types"

type Tone = "success" | "danger" | "warning" | "info" | "muted"

const TONE_TEXT: Record<Tone, string> = {
  success: "text-success",
  danger: "text-destructive",
  warning: "text-warning",
  info: "text-info",
  muted: "text-muted-foreground",
}

const TONE_DOT: Record<Tone, string> = {
  success: "bg-success",
  danger: "bg-destructive",
  warning: "bg-warning",
  info: "bg-info",
  muted: "bg-muted-foreground/50",
}

const TONE_BADGE: Record<Tone, string> = {
  success: "bg-success/10 text-success ring-success/20",
  danger: "bg-destructive/10 text-destructive ring-destructive/20",
  warning: "bg-warning/10 text-warning ring-warning/25",
  info: "bg-info/10 text-info ring-info/20",
  muted: "bg-muted text-muted-foreground ring-border",
}

const DEPLOY: Record<DeployStatus, { label: string; tone: Tone }> = {
  queued: { label: "Queued", tone: "muted" },
  running: { label: "Deploying", tone: "info" },
  succeeded: { label: "Healthy", tone: "success" },
  failed: { label: "Failed", tone: "danger" },
  rolled_back: { label: "Rolled back", tone: "warning" },
  cancelled: { label: "Cancelled", tone: "muted" },
}

/** Deploy-history wording: a past deploy "succeeded" rather than "is healthy". */
const DEPLOY_HISTORY_LABEL: Partial<Record<DeployStatus, string>> = {
  succeeded: "Succeeded",
  running: "Running",
}

export function deployStatusLabel(status: DeployStatus, history = false) {
  return (history && DEPLOY_HISTORY_LABEL[status]) || DEPLOY[status].label
}

function StatusIcon({ status, className }: { status: DeployStatus; className?: string }) {
  const cls = cn("size-3", className)
  switch (status) {
    case "succeeded":
      return <CheckIcon className={cls} strokeWidth={3} />
    case "failed":
      return <XIcon className={cls} strokeWidth={3} />
    case "rolled_back":
      return <Undo2Icon className={cls} strokeWidth={2.5} />
    case "running":
      return <LoaderCircleIcon className={cn(cls, "animate-spin")} strokeWidth={2.5} />
    case "queued":
      return <CircleDashedIcon className={cls} strokeWidth={2.5} />
    case "cancelled":
      return <MinusIcon className={cls} strokeWidth={3} />
  }
}

/** Pill badge for a deploy or service state. */
export function DeployStatusBadge({
  status,
  history = false,
  className,
}: {
  status: DeployStatus
  /** Use past-tense wording ("Succeeded") for deploy history. */
  history?: boolean
  className?: string
}) {
  const { tone } = DEPLOY[status]
  return (
    <span
      className={cn(
        "inline-flex h-5 shrink-0 items-center gap-1 rounded-full px-2 text-xs font-medium whitespace-nowrap ring-1 ring-inset",
        TONE_BADGE[tone],
        className
      )}
    >
      <StatusIcon status={status} />
      {deployStatusLabel(status, history)}
    </span>
  )
}

/** Small coloured dot, used at the start of table rows. */
export function StatusDot({
  status,
  className,
}: {
  status: DeployStatus | "online" | "offline" | "none"
  className?: string
}) {
  const tone: Tone =
    status === "online"
      ? "success"
      : status === "offline" || status === "none"
        ? "muted"
        : DEPLOY[status].tone
  const pulsing = status === "running"
  return (
    <span className={cn("relative inline-flex size-2 shrink-0", className)} aria-hidden>
      {pulsing && (
        <span className={cn("absolute inset-0 animate-ping rounded-full opacity-60", TONE_DOT[tone])} />
      )}
      <span className={cn("relative inline-flex size-2 rounded-full", TONE_DOT[tone])} />
    </span>
  )
}

export function DeviceStatusBadge({ online }: { online: boolean }) {
  return (
    <span
      className={cn(
        "inline-flex h-5 items-center gap-1.5 rounded-full px-2 text-xs font-medium ring-1 ring-inset",
        TONE_BADGE[online ? "success" : "muted"]
      )}
    >
      <StatusDot status={online ? "online" : "offline"} className="size-1.5 [&>span]:size-1.5" />
      {online ? "Online" : "Offline"}
    </span>
  )
}

/** Icon for a step in the deploy timeline. */
export function StepStatusIcon({ status, className }: { status: StepStatus; className?: string }) {
  const base = cn("flex size-5 shrink-0 items-center justify-center rounded-full", className)
  switch (status) {
    case "succeeded":
      return (
        <span className={cn(base, "bg-success text-white dark:text-background")}>
          <CheckIcon className="size-3" strokeWidth={3} />
        </span>
      )
    case "failed":
      return (
        <span className={cn(base, "bg-destructive text-white dark:text-background")}>
          <XIcon className="size-3" strokeWidth={3} />
        </span>
      )
    case "running":
      return (
        <span className={cn(base, "text-info")}>
          <LoaderCircleIcon className="size-5 animate-spin" strokeWidth={2.5} />
        </span>
      )
    case "skipped":
      return (
        <span className={cn(base, "border border-dashed border-muted-foreground/40 text-muted-foreground")}>
          <MinusIcon className="size-3" />
        </span>
      )
    default:
      return (
        <span className={cn(base, "text-muted-foreground/50")}>
          <CircleIcon className="size-5" strokeWidth={1.5} />
        </span>
      )
  }
}

export { TONE_TEXT }
