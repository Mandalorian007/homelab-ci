"use client"

import * as React from "react"
import { useSearchParams } from "next/navigation"
import { CircleCheckIcon, CircleXIcon, LoaderCircleIcon } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { approveDevice, denyDevice } from "@/lib/actions"
import { formatUserCode, normalizeUserCode } from "@/lib/format"

type State =
  | { kind: "entry"; error?: string }
  | { kind: "pending"; action: "approve" | "deny" }
  | { kind: "approved" }
  | { kind: "denied" }

/** Reads ?user_code= (from `hl login`'s link), so it renders inside Suspense. */
export function DeviceCodeForm() {
  const initial = useSearchParams().get("user_code") ?? ""
  return <DeviceCodeFormView initialCode={initial} />
}

export function DeviceCodeFormView({
  initialCode = "",
  disabled,
}: {
  initialCode?: string
  disabled?: boolean
}) {
  const [code, setCode] = React.useState(() => formatUserCode(initialCode))
  const [state, setState] = React.useState<State>({ kind: "entry" })
  const complete = normalizeUserCode(code).length === 8
  const busy = state.kind === "pending"

  async function act(action: "approve" | "deny") {
    setState({ kind: "pending", action })
    try {
      if (action === "approve") await approveDevice(code)
      else await denyDevice(code)
      setState({ kind: action === "approve" ? "approved" : "denied" })
    } catch (e) {
      setState({ kind: "entry", error: e instanceof Error ? e.message : "Something went wrong" })
    }
  }

  if (state.kind === "approved" || state.kind === "denied") {
    const approved = state.kind === "approved"
    return (
      <div className="flex flex-col items-center gap-3 py-2 text-center" role="status">
        {approved ? (
          <CircleCheckIcon className="size-10 text-success" strokeWidth={1.5} />
        ) : (
          <CircleXIcon className="size-10 text-muted-foreground" strokeWidth={1.5} />
        )}
        <div className="space-y-1">
          <p className="font-medium">{approved ? "Device approved" : "Request denied"}</p>
          <p className="text-sm text-muted-foreground">
            {approved
              ? "You're signed in on the device. You can close this tab and return to your terminal."
              : "The device was not signed in. You can close this tab."}
          </p>
        </div>
      </div>
    )
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (complete && !busy) act("approve")
      }}
    >
      <div className="space-y-2">
        <Label htmlFor="user-code" className="sr-only">
          Device code
        </Label>
        <Input
          id="user-code"
          value={code}
          onChange={(e) => setCode(formatUserCode(e.target.value))}
          placeholder="ABCD-EFGH"
          autoComplete="one-time-code"
          autoCapitalize="characters"
          spellCheck={false}
          autoFocus={!initialCode}
          disabled={disabled || busy}
          aria-invalid={state.kind === "entry" && !!state.error}
          aria-describedby="user-code-help"
          className="h-12 text-center font-mono text-xl tracking-[0.3em] uppercase md:text-xl"
        />
        {state.kind === "entry" && state.error ? (
          <p id="user-code-help" className="text-center text-xs text-destructive">
            {state.error}
          </p>
        ) : (
          <p id="user-code-help" className="text-center text-xs text-muted-foreground">
            The code is shown in your terminal after running <code className="font-mono">hl login</code>.
          </p>
        )}
      </div>
      <div className="grid grid-cols-2 gap-2">
        <Button
          type="button"
          variant="outline"
          size="lg"
          className="h-10"
          disabled={disabled || busy || !complete}
          onClick={() => act("deny")}
        >
          {busy && state.action === "deny" && <LoaderCircleIcon className="animate-spin" />}
          Deny
        </Button>
        <Button type="submit" size="lg" className="h-10" disabled={disabled || busy || !complete}>
          {busy && state.action === "approve" && <LoaderCircleIcon className="animate-spin" />}
          Approve
        </Button>
      </div>
      <p className="text-center text-xs leading-relaxed text-balance text-muted-foreground">
        Only approve a code you just requested yourself. The device will be able to act as
        you, with your GitHub permissions.
      </p>
    </form>
  )
}
