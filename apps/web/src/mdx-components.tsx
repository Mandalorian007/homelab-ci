import type { MDXComponents } from "mdx/types";

// Required by @next/mdx in the App Router. Global overrides stay empty on
// purpose: the docs pass their own components through DocPage
// (src/components/docs/mdx.tsx), which keeps client components in the page's
// own module graph.
const components: MDXComponents = {};

export function useMDXComponents(): MDXComponents {
  return components;
}
