import { Suspense } from "react"

import { AppSidebar } from "@/components/shell/app-sidebar"
import { NavUser, NavUserSkeleton } from "@/components/shell/nav-user"
import { SiteFooter } from "@/components/shell/site-footer"
import { SiteHeader } from "@/components/shell/site-header"
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar"
import { getCurrentUser } from "@/lib/data"

export default function AppLayout({ children }: LayoutProps<"/">) {
  // Not awaited: the account menu streams in behind Suspense while the rest
  // of the shell is part of the static shell.
  const userPromise = getCurrentUser()

  return (
    <SidebarProvider>
      <AppSidebar
        account={
          <Suspense fallback={<NavUserSkeleton />}>
            <NavUser userPromise={userPromise} />
          </Suspense>
        }
      />
      <SidebarInset className="min-w-0">
        <SiteHeader />
        <div className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 md:px-6 md:py-8">
          {children}
        </div>
        <SiteFooter />
      </SidebarInset>
    </SidebarProvider>
  )
}
