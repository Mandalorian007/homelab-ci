import type { Metadata } from "next"
import { Suspense } from "react"

import { AuthCard } from "@/components/auth/auth-card"
import { SignInButton, SignInButtonView } from "@/components/auth/sign-in-button"
import { siteConfig } from "@/lib/site"

export const metadata: Metadata = { title: "Sign in" }

export default function SignInPage() {
  return (
    <AuthCard
      title={`Sign in to ${siteConfig.name}`}
      description="Welcome back! Please sign in to continue."
    >
      <Suspense fallback={<SignInButtonView disabled />}>
        <SignInButton />
      </Suspense>
      <p className="text-center text-xs leading-relaxed text-balance text-muted-foreground">
        GitHub is the only way in. Your access to each repo on GitHub decides what you
        can see and deploy here. {siteConfig.name} never stores passwords or secret values.
      </p>
    </AuthCard>
  )
}
