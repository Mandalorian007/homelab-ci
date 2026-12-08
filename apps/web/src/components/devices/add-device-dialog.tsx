"use client"

import * as React from "react"
import Link from "next/link"
import { PlusIcon } from "lucide-react"

import { CommandSnippet } from "@/components/copy-button"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { siteConfig } from "@/lib/site"
import type { InstallationView } from "@/lib/types"

const noopSubscribe = () => () => {}

/** This server's URL, read on the client only (no hydration mismatch). */
function useOrigin() {
  return React.useSyncExternalStore(
    noopSubscribe,
    () => window.location.origin,
    () => "https://homelab.example.com"
  )
}

function sanitizeName(v: string) {
  return v.toLowerCase().replace(/[^a-z0-9-]/g, "-").replace(/-+/g, "-")
}

function sanitizeLabels(v: string) {
  return v
    .split(/[\s,]+/)
    .map((l) => l.toLowerCase().replace(/[^a-z0-9-]/g, ""))
    .filter(Boolean)
    .join(",")
}

function Step({ n, title, children }: { n: number; title: string; children: React.ReactNode }) {
  return (
    <li className="relative flex gap-3">
      <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-medium tabular-nums">
        {n}
      </span>
      <div className="min-w-0 flex-1 space-y-2 pt-0.5">
        <p className="text-sm font-medium">{title}</p>
        {children}
      </div>
    </li>
  )
}

export function AddDeviceDialog({
  installations,
  trigger,
}: {
  installations: InstallationView[]
  trigger?: React.ReactElement
}) {
  const origin = useOrigin()
  const [name, setName] = React.useState("mini")
  const [labels, setLabels] = React.useState("macos,arm64")
  const [installation, setInstallation] = React.useState(installations[0]?.accountLogin ?? "")

  const cleanName = sanitizeName(name) || "<name>"
  const cleanLabels = sanitizeLabels(labels)
  const enroll = [
    `hl agent enroll --name ${cleanName}`,
    cleanLabels && `--labels ${cleanLabels}`,
    installations.length > 1 && installation && `--installation ${installation}`,
  ]
    .filter(Boolean)
    .join(" ")

  return (
    <Dialog>
      <DialogTrigger
        render={
          trigger ?? (
            <Button>
              <PlusIcon />
              Add a device
            </Button>
          )
        }
      />
      <DialogContent className="max-h-[calc(100svh-2rem)] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Add a device</DialogTitle>
          <DialogDescription>
            Run these on the machine that should deploy your services. The agent pulls
            jobs, so the device needs no open ports. Only the installation&apos;s owner
            (the account itself, or an organization admin) can add devices.
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="device-name">Device name</Label>
            <Input id="device-name" value={name} onChange={(e) => setName(e.target.value)} autoComplete="off" />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="device-labels">Labels</Label>
            <Input
              id="device-labels"
              value={labels}
              onChange={(e) => setLabels(e.target.value)}
              placeholder="macos,arm64"
              autoComplete="off"
            />
          </div>
          {installations.length > 1 && (
            <div className="space-y-1.5 sm:col-span-2">
              <Label htmlFor="device-installation">Account</Label>
              <select
                id="device-installation"
                value={installation}
                onChange={(e) => setInstallation(e.target.value)}
                className="h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm dark:bg-input/30"
              >
                {installations.map((i) => (
                  <option key={i.id} value={i.accountLogin}>
                    {i.accountLogin}
                  </option>
                ))}
              </select>
            </div>
          )}
        </div>
        <p className="-mt-1 text-xs text-muted-foreground">
          A <code className="font-mono">.homelab.yml</code> targets a device by its name or
          one of its labels.
        </p>

        <ol className="space-y-4">
          <Step n={1} title="Install the hl CLI">
            <p className="text-sm text-muted-foreground">
              Follow the{" "}
              <Link href={siteConfig.docsUrl} className="text-foreground underline underline-offset-4">
                getting started guide
              </Link>{" "}
              for macOS or Linux.
            </p>
          </Step>
          <Step n={2} title="Sign in from the device">
            <CommandSnippet command={`hl login --server ${origin}`} />
            <p className="text-xs text-muted-foreground">
              It shows a code. Approve it at <span className="font-mono">{origin}/device</span>.
            </p>
          </Step>
          <Step n={3} title="Enroll the agent">
            <CommandSnippet command={enroll} />
          </Step>
          <Step n={4} title="Start the agent">
            <CommandSnippet command="hl agent run" />
            <p className="text-xs text-muted-foreground">
              The device appears on this page after its first heartbeat. To keep it running,
              install it as a launchd or systemd service (see the docs).
            </p>
          </Step>
        </ol>

        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>Done</DialogClose>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
