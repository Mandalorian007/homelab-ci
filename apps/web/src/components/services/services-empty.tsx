import Link from "next/link"
import { BookOpenIcon, LayersIcon } from "lucide-react"

import { GitHubIcon } from "@/components/brand"
import { CopyButton } from "@/components/copy-button"
import { Button } from "@/components/ui/button"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { siteConfig } from "@/lib/site"

const EXAMPLE = `template: docker
target: mini
env: infisical:/my-service/prod   # optional
health: http://localhost:3000/health   # optional
ports: ["3000:3000"]`

export function ServicesEmpty({ installUrl }: { installUrl: string | null }) {
  return (
    <Empty className="border bg-card py-12">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <LayersIcon />
        </EmptyMedia>
        <EmptyTitle>No services yet</EmptyTitle>
        <EmptyDescription>
          Add a <code className="font-mono text-foreground">.homelab.yml</code> to the root
          of a repo the GitHub App can see, then merge to its default branch. The repo shows up here
          and the matching device deploys it.
        </EmptyDescription>
      </EmptyHeader>
      <EmptyContent className="max-w-md">
        <div className="relative w-full rounded-lg border bg-muted/50 text-left">
          <div className="flex items-center justify-between border-b px-3 py-1.5">
            <span className="font-mono text-xs text-muted-foreground">.homelab.yml</span>
            <CopyButton value={EXAMPLE} label="Copy example" />
          </div>
          <pre className="overflow-x-auto px-3 py-2.5 font-mono text-xs leading-relaxed">
            {EXAMPLE}
          </pre>
        </div>
        <div className="flex flex-wrap justify-center gap-2">
          <Button nativeButton={false} render={<Link href={siteConfig.docsUrl} />}>
            <BookOpenIcon />
            Read the docs
          </Button>
          {installUrl && (
            <Button
              variant="outline"
              nativeButton={false}
              render={<a href={installUrl} target="_blank" rel="noreferrer" />}
            >
              <GitHubIcon />
              Choose repos
            </Button>
          )}
        </div>
      </EmptyContent>
    </Empty>
  )
}
