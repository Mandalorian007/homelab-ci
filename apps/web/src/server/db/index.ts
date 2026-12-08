import { drizzle, type PostgresJsDatabase } from "drizzle-orm/postgres-js";
import postgres from "postgres";
import { requireEnv } from "../env";
import * as schema from "./schema";

export type Database = PostgresJsDatabase<typeof schema>;

type DbState = { db: Database; sql: postgres.Sql };

// Kept on globalThis so dev-mode hot reloads don't leak connection pools.
const globalForDb = globalThis as unknown as { __homelabDb?: DbState };

function connect(url: string): DbState {
  const sql = postgres(url, { max: 10, onnotice: () => {} });
  return { sql, db: drizzle(sql, { schema }) };
}

/** The Drizzle client. Connects lazily on first use, from DATABASE_URL. */
export function getDb(): Database {
  if (!globalForDb.__homelabDb) {
    globalForDb.__homelabDb = connect(requireEnv("DATABASE_URL"));
  }
  return globalForDb.__homelabDb.db;
}

/** For tests and scripts: point the client at a specific database. */
export function setDatabaseUrl(url: string): Database {
  globalForDb.__homelabDb = connect(url);
  return globalForDb.__homelabDb.db;
}

export async function closeDb(): Promise<void> {
  const state = globalForDb.__homelabDb;
  globalForDb.__homelabDb = undefined;
  await state?.sql.end({ timeout: 5 });
}

/**
 * A lazy proxy over getDb(), for libraries that want a database object at
 * import time (the Better Auth adapter). Nothing connects until it's used.
 */
export const db: Database = new Proxy({} as Database, {
  get(_target, prop) {
    const real = getDb() as unknown as Record<string | symbol, unknown>;
    const value = real[prop];
    return typeof value === "function" ? (value as (...a: unknown[]) => unknown).bind(real) : value;
  },
});

export { schema };
