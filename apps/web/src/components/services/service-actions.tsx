"use client"

import * as React from "react"
import { useRouter } from "next/navigation"
import { ChevronDownIcon, RotateCwIcon, Undo2Icon } from "lucide-react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { redeploy, rollback } from "@/lib/actions"
import { shortSha } from "@/lib/format"

export type RollbackTarget = { id: number; sha: string; message: string }

const NO_PUSH = "You need push access to this repo on GitHub."

/** Wraps a possibly-disabled control so its tooltip still shows. */
function Gate({ reason, children }: { reason: string | null; children: React.ReactElement }) {
  if (!reason) return children
  return (
    <Tooltip>
      <TooltipTrigger render={<span tabIndex={0} className="inline-flex rounded-lg" />}>
        {children}
      </TooltipTrigger>
      <TooltipContent>{reason}</TooltipContent>
    </Tooltip>
  )
}

export function ServiceActions({
  owner,
  repo,
  canPush,
  currentSha,
  rollbackTargets,
}: {
  owner: string
  repo: string
  canPush: boolean
  currentSha: string | null
  rollbackTargets: RollbackTarget[]
}) {
  const router = useRouter()
  const [pending, setPending] = React.useState<"redeploy" | "rollback" | null>(null)

  async function run(kind: "redeploy" | "rollback", sha?: string) {
    setPending(kind)
    try {
      const { deployId } =
        kind === "redeploy" ? await redeploy(owner, repo) : await rollback(owner, repo, sha)
      toast.success(
        kind === "redeploy"
          ? `Redeploy queued as #${deployId}`
          : `Rollback to ${shortSha(sha)} queued as #${deployId}`
      )
      router.push(`/deploys/${deployId}`)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "Something went wrong")
    } finally {
      setPending(null)
    }
  }

  const redeployReason = !canPush ? NO_PUSH : !currentSha ? "Nothing has been deployed yet." : null
  const rollbackReason = !canPush
    ? NO_PUSH
    : rollbackTargets.length === 0
      ? "There's no earlier successful deploy to roll back to."
      : null

  return (
    <>
      <Gate reason={rollbackReason}>
        <DropdownMenu>
          <DropdownMenuTrigger
            disabled={!!rollbackReason || pending !== null}
            render={<Button variant="outline" />}
          >
            <Undo2Icon />
            {pending === "rollback" ? "Rolling back…" : "Roll back"}
            <ChevronDownIcon className="-mr-0.5 text-muted-foreground" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-72">
            <DropdownMenuGroup>
              <DropdownMenuLabel>Roll back to a previous version</DropdownMenuLabel>
              {rollbackTargets.map((t) => (
                <DropdownMenuItem key={t.id} onClick={() => run("rollback", t.sha)} className="items-start py-1.5">
                  <span className="mt-px font-mono text-xs">{shortSha(t.sha)}</span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate">{t.message}</span>
                    <span className="block text-xs text-muted-foreground">Deploy #{t.id}</span>
                  </span>
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      </Gate>
      <Gate reason={redeployReason}>
        <Button disabled={!!redeployReason || pending !== null} onClick={() => run("redeploy")}>
          <RotateCwIcon className={pending === "redeploy" ? "animate-spin" : undefined} />
          {pending === "redeploy" ? "Redeploying…" : "Redeploy"}
        </Button>
      </Gate>
    </>
  )
}
