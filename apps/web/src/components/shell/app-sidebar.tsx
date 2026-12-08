"use client"

import * as React from "react"
import Link from "next/link"
import { usePathname } from "next/navigation"
import { BookOpenIcon, LayersIcon, ServerIcon } from "lucide-react"

import { LogoMark } from "@/components/brand"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  useSidebar,
} from "@/components/ui/sidebar"
import { siteConfig } from "@/lib/site"

type NavItem = {
  title: string
  href: string
  icon: React.ComponentType
  /** Which paths light this item up. */
  match: (path: string) => boolean
}

const MAIN_NAV: NavItem[] = [
  {
    title: "Services",
    href: "/",
    icon: LayersIcon,
    match: (p) => p === "/" || p.startsWith("/services/") || p.startsWith("/deploys/"),
  },
  {
    title: "Devices",
    href: "/devices",
    icon: ServerIcon,
    match: (p) => p.startsWith("/devices"),
  },
]

const SECONDARY_NAV: NavItem[] = [
  {
    title: "Docs",
    href: siteConfig.docsUrl,
    icon: BookOpenIcon,
    match: (p) => p.startsWith("/docs"),
  },
]

export function AppSidebar({
  account,
  ...props
}: React.ComponentProps<typeof Sidebar> & { account: React.ReactNode }) {
  return (
    <Sidebar collapsible="icon" {...props}>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              size="lg"
              render={<Link href="/" />}
              className="hover:bg-transparent active:bg-transparent"
            >
              <LogoMark />
              <div className="grid flex-1 text-left leading-tight">
                <span className="truncate font-semibold">{siteConfig.name}</span>
                <span className="truncate text-xs text-muted-foreground">Control plane</span>
              </div>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>Deploy</SidebarGroupLabel>
          <SidebarGroupContent>
            <React.Suspense fallback={<NavItems items={MAIN_NAV} pathname={null} />}>
              <ActiveNavItems items={MAIN_NAV} />
            </React.Suspense>
          </SidebarGroupContent>
        </SidebarGroup>
        <SidebarGroup className="mt-auto">
          <SidebarGroupContent>
            <React.Suspense fallback={<NavItems items={SECONDARY_NAV} pathname={null} />}>
              <ActiveNavItems items={SECONDARY_NAV} />
            </React.Suspense>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      <SidebarFooter>{account}</SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}

/** usePathname suspends on routes with dynamic params, so it lives behind Suspense. */
function ActiveNavItems({ items }: { items: NavItem[] }) {
  const pathname = usePathname()
  return <NavItems items={items} pathname={pathname} />
}

function NavItems({ items, pathname }: { items: NavItem[]; pathname: string | null }) {
  const { setOpenMobile } = useSidebar()
  return (
    <SidebarMenu>
      {items.map((item) => {
        const Icon = item.icon
        return (
          <SidebarMenuItem key={item.href}>
            <SidebarMenuButton
              render={<Link href={item.href} onClick={() => setOpenMobile(false)} />}
              isActive={pathname ? item.match(pathname) : false}
              tooltip={item.title}
            >
              <Icon />
              <span>{item.title}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        )
      })}
    </SidebarMenu>
  )
}
