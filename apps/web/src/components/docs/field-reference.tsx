import Link from "next/link";
import { Fragment, type ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { HighlightedCode } from "./highlighted-code";
import { fieldDocs, type FieldDoc } from "@/server/config/homelab-yml";

/** Renders `backtick` spans in schema descriptions as inline code. */
function inlineCode(text: string): ReactNode {
  return text.split(/(`[^`]+`)/g).map((part, i) =>
    part.startsWith("`") && part.endsWith("`") ? (
      <code key={i}>{part.slice(1, -1)}</code>
    ) : (
      <Fragment key={i}>{part}</Fragment>
    )
  );
}

function TemplateBadges({ field }: { field: FieldDoc }) {
  return (
    <span className="inline-flex gap-1">
      {field.templates.map((t) => (
        <Badge key={t} variant="outline" className="font-mono">
          {t}
        </Badge>
      ))}
    </span>
  );
}

/** The summary table at the top of the .homelab.yml reference. */
export function FieldTable() {
  const fields = fieldDocs();
  return (
    <div className="docs-table my-6 w-full overflow-x-auto rounded-lg border">
      <table className="w-full text-sm">
        <thead>
          <tr>
            <th>Field</th>
            <th>Type</th>
            <th>Required</th>
            <th>Default</th>
            <th>Templates</th>
          </tr>
        </thead>
        <tbody>
          {fields.map((f) => (
            <tr key={f.name}>
              <td>
                <Link href={`#${f.name}`} className="font-mono font-medium">
                  {f.name}
                </Link>
              </td>
              <td>
                <code>{f.type}</code>
              </td>
              <td>{f.required ? "Yes" : "No"}</td>
              <td className="text-muted-foreground">{f.default ?? "None"}</td>
              <td>
                <TemplateBadges field={f} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** One section per field, with an h3 the table of contents picks up. */
export function FieldDetails() {
  return (
    <>
      {fieldDocs().map((f) => (
        <section key={f.name}>
          <h3 id={f.name} className="docs-h3">
            <a href={`#${f.name}`} className="font-mono">
              {f.name}
            </a>
          </h3>
          <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
            <Badge variant={f.required ? "default" : "secondary"}>
              {f.required ? "Required" : "Optional"}
            </Badge>
            <TemplateBadges field={f} />
          </div>
          <p className="docs-p">{inlineCode(f.description)}</p>
          <dl className="mt-3 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-sm">
            <dt className="text-muted-foreground">Type</dt>
            <dd>
              <code>{f.type}</code>
            </dd>
            <dt className="text-muted-foreground">Default</dt>
            <dd>{f.default ?? "None"}</dd>
          </dl>
          <HighlightedCode code={f.example} lang="yaml" />
        </section>
      ))}
    </>
  );
}
