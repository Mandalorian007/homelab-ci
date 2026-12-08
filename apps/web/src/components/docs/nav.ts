// The docs table of contents. The order here is the order of the sidebar and
// of the prev/next links. Each slug maps to content/docs/<slug>.mdx (see
// ./content.ts).

export type DocPage = {
  /** Path under /docs. "" is the docs home. */
  slug: string;
  title: string;
  description: string;
  badge?: string;
};

export type DocSection = {
  title: string;
  pages: DocPage[];
};

export const docsNav: DocSection[] = [
  {
    title: "Overview",
    pages: [
      {
        slug: "",
        title: "Introduction",
        description:
          "What homelab-ci is, how a deploy flows, and the vocabulary used in these docs.",
      },
      {
        slug: "getting-started",
        title: "Getting started",
        description:
          "From an empty machine to a service that deploys when you merge to main.",
      },
    ],
  },
  {
    title: "Configuration",
    pages: [
      {
        slug: "homelab-yml",
        title: ".homelab.yml reference",
        description:
          "Every field in .homelab.yml: type, default, which templates use it, and examples.",
      },
      {
        slug: "secrets",
        title: "Secrets with Infisical",
        description:
          "How the env field maps to Infisical, how devices authenticate, masking and rotation.",
      },
    ],
  },
  {
    title: "Templates",
    pages: [
      {
        slug: "templates",
        title: "How templates work",
        description:
          "Why repos pick a template instead of writing steps, and how to choose one.",
      },
      {
        slug: "templates/docker",
        title: "docker",
        description:
          "Build an image on the device and run it with Docker Compose, with health checks and automatic rollback.",
      },
      {
        slug: "templates/compose",
        title: "compose",
        description:
          "Deploy a repo's own Docker Compose file, with secrets, a data-safety check and automatic rollback.",
      },
      {
        slug: "templates/native",
        title: "native",
        description:
          "Run a repo's own deploy script on the host, for services that need it.",
      },
    ],
  },
  {
    title: "Devices",
    pages: [
      {
        slug: "devices",
        title: "Devices and agents",
        description:
          "Enroll a device, target it with labels, and run the agent as a launchd or systemd service.",
      },
    ],
  },
  {
    title: "Reference",
    pages: [
      {
        slug: "cli",
        title: "CLI reference",
        description: "Every hl command and flag, and its --json output.",
      },
      {
        slug: "security",
        title: "Security model",
        description:
          "What runs where, the trust boundaries, and what the control plane never sees.",
      },
      {
        slug: "self-hosting",
        title: "Self-hosting",
        description:
          "Run the control plane: the GitHub App, environment variables, Docker Compose and upgrades.",
      },
    ],
  },
];

export const docPages: DocPage[] = docsNav.flatMap((s) => s.pages);

export function docHref(slug: string): string {
  return slug ? `/docs/${slug}` : "/docs";
}

export function findDoc(slug: string): DocPage | undefined {
  return docPages.find((p) => p.slug === slug);
}

export function findSection(slug: string): DocSection | undefined {
  return docsNav.find((s) => s.pages.some((p) => p.slug === slug));
}

export function prevNext(slug: string): {
  prev?: DocPage;
  next?: DocPage;
} {
  const i = docPages.findIndex((p) => p.slug === slug);
  if (i === -1) return {};
  return { prev: docPages[i - 1], next: docPages[i + 1] };
}
