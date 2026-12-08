"use client"

import * as React from "react"
import { CheckIcon, CopyIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

export function CopyButton({
  value,
  label = "Copy",
  className,
}: {
  value: string
  label?: string
  className?: string
}) {
  const [copied, setCopied] = React.useState(false)

  React.useEffect(() => {
    if (!copied) return
    const t = setTimeout(() => setCopied(false), 1500)
    return () => clearTimeout(t)
  }, [copied])

  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      className={cn("text-muted-foreground hover:text-foreground", className)}
      aria-label={copied ? "Copied" : label}
      title={copied ? "Copied" : label}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value)
          setCopied(true)
        } catch {
          // Clipboard can be blocked (e.g. insecure origin); select-and-copy still works.
        }
      }}
    >
      {copied ? <CheckIcon className="text-success" /> : <CopyIcon />}
    </Button>
  )
}

/** A one-line shell command with a copy button. */
export function CommandSnippet({ command, className }: { command: string; className?: string }) {
  return (
    <div
      className={cn(
        "flex min-w-0 items-center gap-2 rounded-lg border bg-muted/50 py-1 pr-1 pl-3 font-mono text-[13px]",
        className
      )}
    >
      <span className="shrink-0 text-muted-foreground select-none">$</span>
      <code className="min-w-0 flex-1 overflow-x-auto py-1 whitespace-nowrap">{command}</code>
      <CopyButton value={command} label="Copy command" />
    </div>
  )
}
