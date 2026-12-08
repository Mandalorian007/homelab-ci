import type { Metadata } from "next"
import { Suspense } from "react"
import { PlusIcon, ServerIcon } from "lucide-react"

import { AddDeviceDialog } from "@/components/devices/add-device-dialog"
import { DevicesList } from "@/components/devices/devices-list"
import { ListSkeleton } from "@/components/list-skeleton"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { Skeleton } from "@/components/ui/skeleton"
import { getCurrentUser, listDevices } from "@/lib/data"

export const metadata: Metadata = { title: "Devices" }

export default function DevicesPage() {
  return (
    <div className="space-y-6">
      <PageHeader
        title="Devices"
        description="Machines running the hl agent. A device is online if it checked in during the last minute."
        actions={
          <Suspense fallback={<Skeleton className="h-8 w-32" />}>
            <AddDevice />
          </Suspense>
        }
      />
      <Suspense fallback={<ListSkeleton rows={2} columns={6} />}>
        <Devices />
      </Suspense>
    </div>
  )
}

async function AddDevice() {
  const user = await getCurrentUser()
  return <AddDeviceDialog installations={user.installations} />
}

async function Devices() {
  const [devices, user] = await Promise.all([listDevices(), getCurrentUser()])
  if (devices.length === 0) {
    return (
      <Empty className="border bg-card py-12">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <ServerIcon />
          </EmptyMedia>
          <EmptyTitle>No devices yet</EmptyTitle>
          <EmptyDescription>
            Enroll a Mac or Linux machine with the hl agent. Services deploy to the device
            their <code className="font-mono text-foreground">.homelab.yml</code> targets.
          </EmptyDescription>
        </EmptyHeader>
        <EmptyContent>
          <AddDeviceDialog
            installations={user.installations}
            trigger={
              <Button variant="outline">
                <PlusIcon />
                Add your first device
              </Button>
            }
          />
        </EmptyContent>
      </Empty>
    )
  }
  return <DevicesList devices={devices} showAccount={user.installations.length > 1} />
}
