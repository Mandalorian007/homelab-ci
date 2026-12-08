import Link from "next/link"

import { LogoMark } from "@/components/brand"
import { siteConfig } from "@/lib/site"
import { cn } from "@/lib/utils"

/** Clerk-style centred card: header, body, and a muted footer strip. */
export function AuthCard({
  title,
  description,
  children,
  footer,
  className,
}: {
  title: React.ReactNode
  description?: React.ReactNode
  children: React.ReactNode
  footer?: React.ReactNode
  className?: string
}) {
  return (
    <div
      className={cn(
        "w-full max-w-[400px] overflow-hidden rounded-xl bg-card text-card-foreground shadow-sm ring-1 ring-foreground/10",
        className
      )}
    >
      <div className="space-y-6 px-6 py-8 sm:px-10">
        <div className="flex flex-col items-center gap-4 text-center">
          <LogoMark className="size-10 [&_svg]:size-5" />
          <div className="space-y-1">
            <h1 className="text-lg font-semibold tracking-tight">{title}</h1>
            {description && <p className="text-sm text-muted-foreground">{description}</p>}
          </div>
        </div>
        {children}
      </div>
      <div className="border-t bg-muted/40 px-6 py-3.5 text-center text-xs text-muted-foreground sm:px-10">
        {footer ?? (
          <>
            Self-hosted <span className="font-medium text-foreground">{siteConfig.name}</span>
            <span className="mx-1.5" aria-hidden>·</span>
            <Link href={siteConfig.docsUrl} className="hover:text-foreground">
              Docs
            </Link>
          </>
        )}
      </div>
    </div>
  )
}
