import type { Metadata } from "next";
import Link from "next/link";
import { BookOpenIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { DocsNavList } from "@/components/docs/docs-sidebar";
import { DocsMobileNav } from "@/components/docs/mobile-nav";
import "./docs.css";

export const metadata: Metadata = {
  title: {
    template: "%s · homelab-ci docs",
    default: "homelab-ci docs",
  },
  description:
    "Documentation for homelab-ci: deploy to your own devices when you merge to main.",
};

export default function DocsLayout({ children }: LayoutProps<"/docs">) {
  return (
    <div className="docs-root flex min-h-svh flex-col bg-background">
      <header className="sticky top-0 z-40 border-b bg-background/90 backdrop-blur supports-backdrop-filter:bg-background/70">
        <div className="mx-auto flex h-14 max-w-screen-2xl items-center gap-2 px-4 lg:px-6">
          <DocsMobileNav />
          <Link href="/docs" className="flex items-center gap-2 font-semibold">
            <span className="flex size-7 items-center justify-center rounded-md bg-primary text-primary-foreground">
              <BookOpenIcon className="size-4" />
            </span>
            <span>homelab-ci</span>
            <span className="font-normal text-muted-foreground">Docs</span>
          </Link>
          <div className="ml-auto flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              render={<Link href="/" />}
              nativeButton={false}
            >
              Open app
            </Button>
          </div>
        </div>
      </header>

      <div className="mx-auto flex w-full max-w-screen-2xl flex-1">
        <aside className="sticky top-14 hidden h-[calc(100svh-3.5rem)] w-64 shrink-0 overflow-y-auto border-r px-4 py-8 lg:block">
          <DocsNavList />
        </aside>
        <div className="min-w-0 flex-1">{children}</div>
      </div>
    </div>
  );
}
