"use client"

import { signOut } from "@/lib/actions"
import type { MeView } from "@/lib/types"

export function SignedInAs({ user }: { user: Pick<MeView["user"], "githubLogin" | "email"> }) {
  return (
    <span>
      Signed in as{" "}
      <span className="font-medium text-foreground">
        {user.githubLogin ? `@${user.githubLogin}` : user.email}
      </span>
      <span className="mx-1.5" aria-hidden>·</span>
      <button type="button" className="underline-offset-4 hover:text-foreground hover:underline" onClick={() => signOut()}>
        Not you?
      </button>
    </span>
  )
}
