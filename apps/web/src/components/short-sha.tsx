import { shortSha } from "@/lib/format"
import { cn } from "@/lib/utils"

/** Monospace 7-char sha. Links to the commit on GitHub when `repo` is given. */
export function ShortSha({
  sha,
  repo,
  className,
}: {
  sha: string | null | undefined
  /** "owner/name" */
  repo?: string
  className?: string
}) {
  const cls = cn(
    "font-mono text-[0.8125rem] tabular-nums",
    !sha && "text-muted-foreground",
    className
  )
  if (sha && repo) {
    return (
      <a
        href={`https://github.com/${repo}/commit/${sha}`}
        target="_blank"
        rel="noreferrer"
        title={sha}
        className={cn(cls, "underline-offset-4 hover:underline")}
      >
        {shortSha(sha)}
      </a>
    )
  }
  return (
    <span className={cls} title={sha ?? undefined}>
      {shortSha(sha)}
    </span>
  )
}
