import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { loadDoc } from "./content";
import { docsMdxComponents } from "./mdx";
import { docHref, findDoc, findSection, prevNext } from "./nav";
import { TableOfContents } from "./toc";

export function docMetadata(slug: string): Metadata {
  const doc = findDoc(slug);
  if (!doc) return {};
  return {
    title: slug ? doc.title : { absolute: "homelab-ci docs" },
    description: doc.description,
  };
}

export function DocPageSkeleton() {
  return (
    <div className="px-4 py-8 sm:px-6 lg:px-10 lg:py-10">
      <div className="mx-auto w-full max-w-3xl">
        <Skeleton className="mb-3 h-4 w-24" />
        <Skeleton className="h-9 w-2/3" />
        <Skeleton className="mt-4 h-5 w-full" />
        <div className="mt-10 flex flex-col gap-3">
          <Skeleton className="h-4 w-full" />
          <Skeleton className="h-4 w-11/12" />
          <Skeleton className="h-4 w-4/5" />
          <Skeleton className="mt-4 h-32 w-full" />
        </div>
      </div>
    </div>
  );
}

export async function DocPage({ slug }: { slug: string }) {
  const doc = findDoc(slug);
  const Content = await loadDoc(slug);
  if (!doc || !Content) notFound();

  const section = findSection(slug);
  const { prev, next } = prevNext(slug);

  return (
    <div className="flex gap-10 px-4 py-8 sm:px-6 lg:px-10 lg:py-10">
      <article className="mx-auto w-full max-w-3xl min-w-0">
        <header className="mb-8">
          {section ? (
            <p className="mb-2 text-sm font-medium text-muted-foreground">
              {section.title}
            </p>
          ) : null}
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="text-3xl font-semibold tracking-tight">
              {doc.title}
            </h1>
            {doc.badge ? (
              <Badge variant="outline">Coming in milestone 2</Badge>
            ) : null}
          </div>
          <p className="mt-3 text-base text-muted-foreground">
            {doc.description}
          </p>
        </header>

        <div data-docs-content>
          <Content components={docsMdxComponents} />
        </div>

        <nav
          aria-label="Pagination"
          className="mt-16 grid gap-4 border-t pt-6 sm:grid-cols-2"
        >
          {prev ? (
            <Link
              href={docHref(prev.slug)}
              className="group flex flex-col gap-1 rounded-lg border p-4 transition-colors hover:bg-muted/50"
            >
              <span className="flex items-center gap-1 text-xs text-muted-foreground">
                <ChevronLeftIcon className="size-3.5" /> Previous
              </span>
              <span className="font-medium">{prev.title}</span>
            </Link>
          ) : (
            <span className="hidden sm:block" />
          )}
          {next ? (
            <Link
              href={docHref(next.slug)}
              className="group flex flex-col items-end gap-1 rounded-lg border p-4 text-right transition-colors hover:bg-muted/50"
            >
              <span className="flex items-center gap-1 text-xs text-muted-foreground">
                Next <ChevronRightIcon className="size-3.5" />
              </span>
              <span className="font-medium">{next.title}</span>
            </Link>
          ) : null}
        </nav>
      </article>

      <aside className="sticky top-24 hidden h-fit max-h-[calc(100svh-8rem)] w-56 shrink-0 overflow-y-auto xl:block">
        <TableOfContents />
      </aside>
    </div>
  );
}
