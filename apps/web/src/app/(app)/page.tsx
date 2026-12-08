import type { Metadata } from "next"
import { Suspense } from "react"

import { ListSkeleton } from "@/components/list-skeleton"
import { PageHeader } from "@/components/page-header"
import { ServicesEmpty } from "@/components/services/services-empty"
import { ServicesList } from "@/components/services/services-list"
import { listServices } from "@/lib/data"
import { githubAppInstallUrl } from "@/server/env"

export const metadata: Metadata = { title: "Services" }

export default function ServicesPage() {
  return (
    <div className="space-y-6">
      <PageHeader
        title="Services"
        description="Repos with a .homelab.yml, and what's running on each device."
      />
      <Suspense fallback={<ListSkeleton rows={4} columns={7} />}>
        <Services />
      </Suspense>
    </div>
  )
}

async function Services() {
  const services = await listServices()
  if (services.length === 0) return <ServicesEmpty installUrl={githubAppInstallUrl()} />
  return <ServicesList services={services} />
}
