import type { ReactNode } from "react";
import { AlertTriangleIcon, InfoIcon, LightbulbIcon } from "lucide-react";
import { cn } from "@/lib/utils";

const variants = {
  note: { icon: InfoIcon, className: "" },
  tip: { icon: LightbulbIcon, className: "" },
  warning: {
    icon: AlertTriangleIcon,
    className:
      "border-amber-500/40 bg-amber-500/5 [&>svg]:text-amber-600 dark:[&>svg]:text-amber-400",
  },
} as const;

export function Callout({
  type = "note",
  title,
  children,
}: {
  type?: keyof typeof variants;
  title?: string;
  children: ReactNode;
}) {
  const { icon: Icon, className } = variants[type];
  return (
    <div
      role="note"
      className={cn(
        "docs-callout my-6 grid grid-cols-[auto_1fr] gap-x-3 rounded-lg border bg-muted/30 px-4 py-3 text-sm",
        className
      )}
    >
      <Icon className="mt-0.5 size-4 text-muted-foreground" />
      <div className="min-w-0 [&>p:first-child]:mt-0 [&>p]:mt-2 [&>p]:leading-relaxed">
        {title ? <p className="font-medium text-foreground">{title}</p> : null}
        {children}
      </div>
    </div>
  );
}

/** A numbered walkthrough. Each child <Step> gets a counter. */
export function Steps({ children }: { children: ReactNode }) {
  return <div className="docs-steps my-6 ml-3 border-l pl-6">{children}</div>;
}
