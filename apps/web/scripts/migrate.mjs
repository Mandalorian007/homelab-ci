// Applies the SQL migrations in ./drizzle with drizzle-orm's migrator.
// Plain JS so it runs with node in the production image, which has no
// drizzle-kit or tsx. Used by the `migrate` service in deploy/compose.yml:
//   node migrate/migrate.mjs
import { existsSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { drizzle } from "drizzle-orm/postgres-js";
import { migrate } from "drizzle-orm/postgres-js/migrator";
import postgres from "postgres";

const url = process.env.DATABASE_URL;
if (!url) {
  console.error("migrate: DATABASE_URL is not set");
  process.exit(1);
}

const here = path.dirname(fileURLToPath(import.meta.url));
// In the image the migrations sit next to this file; in the repo they're in ../drizzle.
const migrationsFolder =
  process.env.MIGRATIONS_DIR ??
  [path.join(here, "drizzle"), path.join(here, "..", "drizzle")].find((d) => existsSync(d));
if (!migrationsFolder) {
  console.error("migrate: no drizzle migrations folder found");
  process.exit(1);
}

const sql = postgres(url, { max: 1, onnotice: () => {} });
try {
  await migrate(drizzle(sql), { migrationsFolder });
  console.log(`migrate: up to date (${migrationsFolder})`);
} catch (err) {
  console.error("migrate: failed:", err);
  process.exitCode = 1;
} finally {
  await sql.end({ timeout: 5 });
}
