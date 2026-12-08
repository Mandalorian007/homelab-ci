import "server-only";
import { eq } from "drizzle-orm";
import { getDb } from "../db";
import { user } from "../db/schema";
import { githubAppInstallUrl } from "../env";
import { getUserAccess } from "../github/user-access";
import { ServiceError } from "./errors";
import type { MeView, Viewer } from "./types";

/** The signed-in user and the installations they can access. */
export async function getMe(viewer: Viewer): Promise<MeView> {
  const [row] = await getDb().select().from(user).where(eq(user.id, viewer.id)).limit(1);
  if (!row) throw new ServiceError("unauthorized", "user not found");
  const access = await getUserAccess(viewer.id);
  return {
    user: {
      id: row.id,
      name: row.name,
      email: row.email,
      image: row.image,
      githubLogin: row.githubLogin,
    },
    installations: access.installations,
    installUrl: githubAppInstallUrl(),
  };
}
