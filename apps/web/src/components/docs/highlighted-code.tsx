import { codeToHtml } from "shiki";
import { CodeBlock } from "./code-block";

// Highlights code generated at render time (e.g. schema examples) with the
// same themes rehype-pretty-code uses for code fences in MDX.
// Cached so the docs stay fully static: shiki reads the clock internally,
// which cacheComponents otherwise treats as request-time data.
async function highlight(code: string, lang: string) {
  "use cache";
  return codeToHtml(code, {
    lang,
    themes: { light: "github-light", dark: "github-dark" },
    defaultColor: false,
    structure: "inline",
  });
}

export async function HighlightedCode({
  code,
  lang,
}: {
  code: string;
  lang: string;
}) {
  const html = await highlight(code, lang);

  return (
    <figure data-rehype-pretty-code-figure="">
      <CodeBlock data-language={lang}>
        <code
          data-language={lang}
          className="block px-4"
          dangerouslySetInnerHTML={{ __html: html }}
        />
      </CodeBlock>
    </figure>
  );
}
