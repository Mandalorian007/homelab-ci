import type { MDXComponents } from "mdx/types";
import Link from "next/link";
import type { ComponentProps } from "react";
import { Callout, Steps } from "@/components/docs/callout";
import { CodeBlock } from "@/components/docs/code-block";
import { FieldDetails, FieldTable } from "@/components/docs/field-reference";
import { cn } from "@/lib/utils";

function heading(Tag: "h2" | "h3" | "h4", className: string) {
  function Heading({ id, children, ...props }: ComponentProps<"h2">) {
    return (
      <Tag id={id} className={cn("group", className)} {...props}>
        {children}
        {id ? (
          <a
            href={`#${id}`}
            aria-label="Link to this section"
            className="ml-2 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
          >
            #
          </a>
        ) : null}
      </Tag>
    );
  }
  Heading.displayName = Tag;
  return Heading;
}

const components = {
  h2: heading("h2", "docs-h2"),
  h3: heading("h3", "docs-h3"),
  h4: heading("h4", "docs-h4"),
  p: (props) => <p className="docs-p" {...props} />,
  a: ({ href = "", children, ...props }) => {
    if (href.startsWith("/") || href.startsWith("#")) {
      return (
        <Link href={href} className="docs-link" {...props}>
          {children}
        </Link>
      );
    }
    return (
      <a
        href={href}
        className="docs-link"
        target="_blank"
        rel="noreferrer"
        {...props}
      >
        {children}
      </a>
    );
  },
  ul: (props) => <ul className="docs-ul" {...props} />,
  ol: (props) => <ol className="docs-ol" {...props} />,
  blockquote: (props) => <blockquote className="docs-blockquote" {...props} />,
  hr: () => <hr className="my-10 border-border" />,
  table: (props) => (
    <div className="docs-table my-6 w-full overflow-x-auto rounded-lg border">
      <table className="w-full text-sm" {...props} />
    </div>
  ),
  pre: (props) => <CodeBlock {...props} />,
  Callout,
  Steps,
  FieldTable,
  FieldDetails,
} satisfies MDXComponents;

/** MDX element overrides for /docs. DocPage passes these to each page. */
export const docsMdxComponents: MDXComponents = components;
