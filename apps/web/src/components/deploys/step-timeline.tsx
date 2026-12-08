import { StepStatusIcon } from "@/components/status"
import { Duration } from "@/components/time"
import { cn } from "@/lib/utils"
import type { DeployStep } from "@/lib/types"

const STEP_LABEL: Record<string, string> = {
  clone: "Clone",
  build: "Build",
  env: "Secrets",
  up: "Start",
  health: "Health check",
  deploy: "Deploy script",
  rollback: "Roll back",
}

/** Deploy steps: vertical on mobile, a horizontal track from `sm` up. */
export function StepTimeline({ steps }: { steps: DeployStep[] }) {
  return (
    <ol className="flex flex-col gap-0 sm:flex-row sm:gap-2">
      {steps.map((step, i) => {
        const last = i === steps.length - 1
        return (
          <li key={step.name} className="relative flex flex-1 gap-3 pb-4 last:pb-0 sm:flex-col sm:gap-2 sm:pb-0">
            {/* connector */}
            {!last && (
              <span
                aria-hidden
                className={cn(
                  "absolute top-6 bottom-0 left-2.5 w-px -translate-x-1/2 bg-border",
                  "sm:top-2.5 sm:right-0 sm:bottom-auto sm:left-7 sm:h-px sm:w-auto sm:translate-x-0",
                  step.status === "succeeded" && "bg-success/40"
                )}
              />
            )}
            <StepStatusIcon status={step.status} className="relative z-10 bg-card" />
            <div className="min-w-0 sm:pr-2">
              <div
                className={cn(
                  "text-sm font-medium",
                  (step.status === "pending" || step.status === "skipped") && "text-muted-foreground"
                )}
              >
                {STEP_LABEL[step.name] ?? step.name}
              </div>
              <div className="text-xs text-muted-foreground">
                {step.status === "pending" ? (
                  "Waiting"
                ) : step.status === "skipped" ? (
                  "Skipped"
                ) : (
                  <Duration start={step.startedAt ?? null} end={step.finishedAt ?? null} />
                )}
              </div>
            </div>
          </li>
        )
      })}
    </ol>
  )
}
