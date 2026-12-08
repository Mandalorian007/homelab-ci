import type { Metadata } from "next";
import { Suspense } from "react";
import { DocPage, DocPageSkeleton, docMetadata } from "@/components/docs/doc-page";
import { docPages } from "@/components/docs/nav";

// Every docs page is prerendered at build time.
export function generateStaticParams() {
  return docPages
    .filter((p) => p.slug !== "")
    .map((p) => ({ slug: p.slug.split("/") }));
}

export async function generateMetadata({
  params,
}: PageProps<"/docs/[...slug]">): Promise<Metadata> {
  const { slug } = await params;
  return docMetadata(slug.join("/"));
}

// params is URL data: read it inside Suspense so all docs links share one
// prefetched shell (Partial Prefetching). The pages are still fully static.
export default function DocsSlugPage({ params }: PageProps<"/docs/[...slug]">) {
  return (
    <Suspense fallback={<DocPageSkeleton />}>
      <SlugDoc params={params} />
    </Suspense>
  );
}

async function SlugDoc({ params }: Pick<PageProps<"/docs/[...slug]">, "params">) {
  const { slug } = await params;
  return <DocPage slug={slug.join("/")} />;
}
