import type { Metadata } from "next"
import { Suspense } from "react"

import { AuthCard } from "@/components/auth/auth-card"
import { DeviceCodeForm, DeviceCodeFormView } from "@/components/auth/device-code-form"
import { SignedInAs } from "@/components/auth/signed-in-as"
import { Skeleton } from "@/components/ui/skeleton"
import { getCurrentUser } from "@/lib/data"

export const metadata: Metadata = { title: "Device sign-in" }

/**
 * Device flow verification page (`hl login`). proxy.ts sends signed-out
 * visitors to /sign-in?callbackURL=/device?user_code=… first.
 */
export default function DevicePage() {
  return (
    <AuthCard
      title="Sign in a device"
      description="Enter the code shown in your terminal."
      footer={
        <Suspense fallback={<Skeleton className="mx-auto h-4 w-40" />}>
          <SignedInAsFooter />
        </Suspense>
      }
    >
      <Suspense fallback={<DeviceCodeFormView disabled />}>
        <DeviceCodeForm />
      </Suspense>
    </AuthCard>
  )
}

async function SignedInAsFooter() {
  const user = await getCurrentUser()
  return <SignedInAs user={user.user} />
}
