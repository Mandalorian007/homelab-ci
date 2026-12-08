"use client"

import * as React from "react"
import { useTheme } from "next-themes"
import {
  BracesIcon,
  Building2Icon,
  ChevronsUpDownIcon,
  LogOutIcon,
  MonitorIcon,
  MoonIcon,
  SunIcon,
} from "lucide-react"
import { toast } from "sonner"

import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar"
import { Skeleton } from "@/components/ui/skeleton"
import { signOut } from "@/lib/actions"
import { siteConfig } from "@/lib/site"
import type { MeView } from "@/lib/types"

function initials(name: string) {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((p) => p[0]?.toUpperCase())
    .join("")
}

export function UserAvatar({
  user,
  size,
}: {
  user: Pick<MeView["user"], "name" | "image">
  size?: "sm" | "default" | "lg"
}) {
  return (
    <Avatar size={size} className="rounded-lg after:rounded-lg">
      {user.image && <AvatarImage src={user.image} alt="" className="rounded-lg" />}
      <AvatarFallback className="rounded-lg text-xs font-medium">
        {initials(user.name)}
      </AvatarFallback>
    </Avatar>
  )
}

/** Clerk-style account menu in the sidebar footer. */
export function NavUser({ userPromise }: { userPromise: Promise<MeView> }) {
  const me = React.use(userPromise)
  const user = me.user
  const handle = user.githubLogin ? `@${user.githubLogin}` : user.email
  const { isMobile } = useSidebar()
  const { theme, setTheme } = useTheme()

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <SidebarMenuButton
                size="lg"
                className="data-popup-open:bg-sidebar-accent data-popup-open:text-sidebar-accent-foreground"
              />
            }
          >
            <UserAvatar user={user} />
            <div className="grid flex-1 text-left text-sm leading-tight">
              <span className="truncate font-medium">{user.name}</span>
              <span className="truncate text-xs text-muted-foreground">{handle}</span>
            </div>
            <ChevronsUpDownIcon className="ml-auto size-4 text-muted-foreground" />
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--anchor-width) min-w-64"
            side={isMobile ? "top" : "right"}
            align="end"
            sideOffset={8}
          >
            <div className="flex items-center gap-3 px-2 py-2.5">
              <UserAvatar user={user} size="lg" />
              <div className="grid min-w-0 flex-1 leading-tight">
                <span className="truncate text-sm font-medium">{user.name}</span>
                <span className="truncate text-xs text-muted-foreground">{handle}</span>
              </div>
            </div>
            <DropdownMenuSeparator />
            <DropdownMenuGroup>
              <DropdownMenuItem
                render={<a href={me.installUrl ?? siteConfig.installUrl} target="_blank" rel="noreferrer" />}
              >
                <Building2Icon />
                Manage installations
              </DropdownMenuItem>
              <DropdownMenuItem
                render={<a href={siteConfig.apiSpecUrl} target="_blank" rel="noreferrer" />}
              >
                <BracesIcon />
                API spec
              </DropdownMenuItem>
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
            <DropdownMenuGroup>
              <DropdownMenuLabel>Theme</DropdownMenuLabel>
              <DropdownMenuRadioGroup value={theme ?? "system"} onValueChange={(v) => setTheme(String(v))}>
                <DropdownMenuRadioItem value="light" closeOnClick={false}>
                  <SunIcon />
                  Light
                </DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="dark" closeOnClick={false}>
                  <MoonIcon />
                  Dark
                </DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="system" closeOnClick={false}>
                  <MonitorIcon />
                  System
                </DropdownMenuRadioItem>
              </DropdownMenuRadioGroup>
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={async () => {
                try {
                  await signOut()
                } catch (e) {
                  toast.error(e instanceof Error ? e.message : "Sign-out failed")
                }
              }}
            >
              <LogOutIcon />
              Sign out
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}

export function NavUserSkeleton() {
  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <div className="flex h-12 items-center gap-2 px-2">
          <Skeleton className="size-8 shrink-0 rounded-lg" />
          <div className="flex flex-1 flex-col gap-1.5 group-data-[collapsible=icon]:hidden">
            <Skeleton className="h-3.5 w-24" />
            <Skeleton className="h-3 w-16" />
          </div>
        </div>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
