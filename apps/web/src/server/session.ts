import "server-only";
import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { auth } from "./auth";

/** The narrow user shape pages get. Pass it to services as the Viewer. */
export type CurrentUser = {
  id: string;
  name: string;
  email: string;
  image: string | null;
  githubLogin: string | null;
};

/**
 * The signed-in user, for Server Components (the Data Access Layer). Reads
 * the session cookie, so call it inside a <Suspense> boundary. Redirects to
 * /sign-in when there's no session.
 */
export async function getCurrentUser(): Promise<CurrentUser> {
  "use cache: private";

  const session = await auth.api.getSession({ headers: await headers() });
  if (!session) {
    redirect("/sign-in");
  }
  const u = session.user;
  return {
    id: u.id,
    name: u.name,
    email: u.email,
    image: u.image ?? null,
    githubLogin: (u as { githubLogin?: string | null }).githubLogin ?? null,
  };
}

/** Like getCurrentUser(), but returns null instead of redirecting. */
export async function getOptionalUser(): Promise<CurrentUser | null> {
  "use cache: private";

  const session = await auth.api.getSession({ headers: await headers() });
  if (!session) return null;
  const u = session.user;
  return {
    id: u.id,
    name: u.name,
    email: u.email,
    image: u.image ?? null,
    githubLogin: (u as { githubLogin?: string | null }).githubLogin ?? null,
  };
}
