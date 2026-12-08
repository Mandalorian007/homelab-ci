import Link from "next/link"

import { GitHubIcon } from "@/components/brand"
import { siteConfig } from "@/lib/site"

export function SiteFooter() {
  return (
    <footer className="border-t px-4 py-4 text-xs text-muted-foreground md:px-6">
      <div className="mx-auto flex w-full max-w-6xl flex-wrap items-center justify-between gap-x-6 gap-y-2">
        <span>
          {siteConfig.name} <span className="font-mono">v{siteConfig.version}</span>
        </span>
        <nav className="flex items-center gap-4">
          <Link href={siteConfig.docsUrl} className="hover:text-foreground">
            Docs
          </Link>
          <a href={siteConfig.apiSpecUrl} target="_blank" rel="noreferrer" className="hover:text-foreground">
            API spec
          </a>
          <a
            href={siteConfig.repoUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 hover:text-foreground"
          >
            <GitHubIcon className="size-3.5" />
            GitHub
          </a>
        </nav>
      </div>
    </footer>
  )
}
