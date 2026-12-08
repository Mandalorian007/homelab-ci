import type { MDXContent } from "mdx/types";

// Maps each docs slug to its MDX file in content/docs. Static imports keep
// every page in the build and let the docs prerender as static HTML.
const loaders: Record<string, () => Promise<{ default: MDXContent }>> = {
  "": () => import("../../../content/docs/index.mdx"),
  "getting-started": () => import("../../../content/docs/getting-started.mdx"),
  "homelab-yml": () => import("../../../content/docs/homelab-yml.mdx"),
  secrets: () => import("../../../content/docs/secrets.mdx"),
  templates: () => import("../../../content/docs/templates/index.mdx"),
  "templates/docker": () => import("../../../content/docs/templates/docker.mdx"),
  "templates/compose": () => import("../../../content/docs/templates/compose.mdx"),
  "templates/native": () => import("../../../content/docs/templates/native.mdx"),
  devices: () => import("../../../content/docs/devices.mdx"),
  cli: () => import("../../../content/docs/cli.mdx"),
  security: () => import("../../../content/docs/security.mdx"),
  "self-hosting": () => import("../../../content/docs/self-hosting.mdx"),
};

export async function loadDoc(slug: string): Promise<MDXContent | undefined> {
  const load = loaders[slug];
  if (!load) return undefined;
  return (await load()).default;
}

export const contentSlugs = Object.keys(loaders);
