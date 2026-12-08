"use client"

import * as React from "react"
import Link from "next/link"
import { usePathname } from "next/navigation"

import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb"
import { Separator } from "@/components/ui/separator"
import { SidebarTrigger } from "@/components/ui/sidebar"
import { ThemeToggle } from "./theme-toggle"

type Crumb = { label: string; href?: string }

function crumbsFor(pathname: string): Crumb[] {
  const parts = pathname.split("/").filter(Boolean).map(decodeURIComponent)
  if (parts.length === 0) return [{ label: "Services" }]
  switch (parts[0]) {
    case "services":
      return [
        { label: "Services", href: "/" },
        { label: parts.length >= 3 ? `${parts[1]}/${parts[2]}` : (parts[1] ?? "") },
      ]
    case "deploys":
      return [
        { label: "Services", href: "/" },
        { label: `Deploy #${parts[1] ?? ""}` },
      ]
    case "devices":
      return [{ label: "Devices" }]
    default:
      return [{ label: parts[parts.length - 1] }]
  }
}

function PathBreadcrumb() {
  const pathname = usePathname()
  const crumbs = crumbsFor(pathname)
  return (
    <Breadcrumb className="min-w-0">
      <BreadcrumbList className="flex-nowrap">
        {crumbs.map((c, i) => {
          const last = i === crumbs.length - 1
          return (
            <React.Fragment key={i}>
              <BreadcrumbItem className={last ? "min-w-0" : "hidden sm:inline-flex"}>
                {last || !c.href ? (
                  <BreadcrumbPage className="truncate">{c.label}</BreadcrumbPage>
                ) : (
                  <BreadcrumbLink render={<Link href={c.href} />}>{c.label}</BreadcrumbLink>
                )}
              </BreadcrumbItem>
              {!last && <BreadcrumbSeparator className="hidden sm:block" />}
            </React.Fragment>
          )
        })}
      </BreadcrumbList>
    </Breadcrumb>
  )
}

export function SiteHeader() {
  return (
    <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-2 border-b bg-background/95 px-4 backdrop-blur supports-backdrop-filter:bg-background/80 md:px-6">
      <SidebarTrigger className="-ml-1.5" />
      <Separator orientation="vertical" className="mx-1 h-4 data-[orientation=vertical]:self-center" />
      <React.Suspense fallback={<div className="h-4 w-24 rounded bg-muted" />}>
        <PathBreadcrumb />
      </React.Suspense>
      <div className="ml-auto flex items-center gap-1">
        <ThemeToggle />
      </div>
    </header>
  )
}
