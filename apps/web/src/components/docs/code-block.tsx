"use client";

import { useRef, useState, type ComponentProps } from "react";
import { CheckIcon, CopyIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

// Replaces <pre> in MDX. The copy button copies the text of the block, not
// the highlighted HTML.
export function CodeBlock({ className, children, ...props }: ComponentProps<"pre">) {
  const ref = useRef<HTMLPreElement>(null);
  const [copied, setCopied] = useState(false);

  async function copy() {
    const text = ref.current?.innerText ?? "";
    try {
      await navigator.clipboard.writeText(text.replace(/\n$/, ""));
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard access can be denied; nothing useful to show.
    }
  }

  return (
    <div className="group/code relative">
      <pre
        ref={ref}
        className={cn(
          "overflow-x-auto rounded-lg border bg-muted/40 py-3 text-[13px] leading-relaxed",
          className
        )}
        {...props}
      >
        {children}
      </pre>
      <Button
        type="button"
        variant="outline"
        size="icon-sm"
        onClick={copy}
        aria-label={copied ? "Copied" : "Copy code"}
        className="absolute top-2 right-2 bg-background opacity-100 transition-opacity md:opacity-0 md:group-hover/code:opacity-100 md:focus-visible:opacity-100"
      >
        {copied ? <CheckIcon /> : <CopyIcon />}
      </Button>
    </div>
  );
}
