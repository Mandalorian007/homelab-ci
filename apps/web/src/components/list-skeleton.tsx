import { Card } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"

/** Loading placeholder for a table on desktop / card list on mobile. */
export function ListSkeleton({ rows = 4, columns = 5 }: { rows?: number; columns?: number }) {
  return (
    <>
      <Card className="hidden gap-0 py-0 md:flex" aria-busy>
        <div className="flex h-10 items-center gap-6 border-b px-4">
          {Array.from({ length: columns }).map((_, i) => (
            <Skeleton key={i} className="h-3 w-16" />
          ))}
        </div>
        {Array.from({ length: rows }).map((_, r) => (
          <div key={r} className="flex h-14 items-center gap-6 border-b px-4 last:border-0">
            <Skeleton className="size-2 rounded-full" />
            <div className="w-40 space-y-1.5">
              <Skeleton className="h-3.5 w-32" />
              <Skeleton className="h-3 w-16" />
            </div>
            {Array.from({ length: columns - 2 }).map((_, i) => (
              <Skeleton key={i} className="h-3.5 w-16" />
            ))}
            <Skeleton className="ml-auto h-3.5 w-12" />
          </div>
        ))}
      </Card>
      <div className="grid gap-3 md:hidden" aria-busy>
        {Array.from({ length: rows }).map((_, r) => (
          <div key={r} className="flex items-center gap-3 rounded-xl p-4 ring-1 ring-foreground/10">
            <Skeleton className="size-2 rounded-full" />
            <div className="flex-1 space-y-2">
              <Skeleton className="h-4 w-40" />
              <Skeleton className="h-3 w-56" />
            </div>
          </div>
        ))}
      </div>
    </>
  )
}

export function CardSkeleton({ lines = 3 }: { lines?: number }) {
  return (
    <Card className="gap-3 p-4" aria-busy>
      <Skeleton className="h-4 w-32" />
      {Array.from({ length: lines }).map((_, i) => (
        <Skeleton key={i} className="h-3.5 w-full max-w-md" />
      ))}
    </Card>
  )
}
