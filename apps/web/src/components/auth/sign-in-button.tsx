"use client"

import * as React from "react"
import { useSearchParams } from "next/navigation"
import { LoaderCircleIcon } from "lucide-react"
import { toast } from "sonner"

import { GitHubIcon } from "@/components/brand"
import { Button } from "@/components/ui/button"
import { signInWithGitHub } from "@/lib/actions"

/** Reads ?callbackURL= (set by proxy.ts), so it renders inside Suspense. */
export function SignInButton() {
  const callbackURL = useSearchParams().get("callbackURL")
  return <SignInButtonView callbackURL={callbackURL} />
}

export function SignInButtonView({
  callbackURL,
  disabled,
}: {
  callbackURL?: string | null
  disabled?: boolean
}) {
  const [pending, setPending] = React.useState(false)
  return (
    <Button
      variant="outline"
      size="lg"
      className="h-10 w-full gap-2 text-sm"
      disabled={disabled || pending}
      onClick={async () => {
        setPending(true)
        try {
          // On success the browser navigates to GitHub, so `pending` stays on.
          await signInWithGitHub(callbackURL)
        } catch (e) {
          setPending(false)
          toast.error(e instanceof Error ? e.message : "Sign-in failed")
        }
      }}
    >
      {pending ? <LoaderCircleIcon className="animate-spin" /> : <GitHubIcon />}
      Continue with GitHub
    </Button>
  )
}
