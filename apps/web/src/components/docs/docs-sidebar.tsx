"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/utils";
import { docHref, docsNav } from "./nav";

export function DocsNavList({ onNavigate }: { onNavigate?: () => void }) {
  const pathname = usePathname();

  return (
    <nav aria-label="Docs" className="flex flex-col gap-6 text-sm">
      {docsNav.map((section) => (
        <div key={section.title} className="flex flex-col gap-1">
          <h4 className="px-2 pb-1 text-xs font-medium text-muted-foreground">
            {section.title}
          </h4>
          {section.pages.map((page) => {
            const href = docHref(page.slug);
            const active = pathname === href;
            return (
              <Link
                key={page.slug}
                href={href}
                onClick={onNavigate}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "flex h-8 items-center justify-between gap-2 rounded-md px-2 text-foreground/80 transition-colors hover:bg-muted hover:text-foreground",
                  active && "bg-muted font-medium text-foreground"
                )}
              >
                <span className="truncate">{page.title}</span>
                {page.badge ? (
                  <span className="rounded border px-1 text-[10px] font-medium text-muted-foreground">
                    {page.badge}
                  </span>
                ) : null}
              </Link>
            );
          })}
        </div>
      ))}
    </nav>
  );
}
