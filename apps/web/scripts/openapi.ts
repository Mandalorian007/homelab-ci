/**
 * Writes the OpenAPI 3.1 spec to openapi/openapi.json at the repo root.
 * Needs no env, database or GitHub credentials. Run with `pnpm openapi`.
 */
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { createApp, openApiConfig } from "../src/server/api/app";

const out = resolve(import.meta.dirname, "../../../openapi/openapi.json");
const doc = createApp().getOpenAPI31Document(openApiConfig);
mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, JSON.stringify(doc, null, 2) + "\n");
console.log(`wrote ${out}`);
