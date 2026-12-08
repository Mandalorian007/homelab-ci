import { handle } from "hono/vercel";
import { connection } from "next/server";
import { createApp } from "@/server/api/app";

const handler = handle(createApp());

// Every API response depends on the request, so never prerender.
async function route(request: Request) {
  await connection();
  return handler(request);
}

export { route as GET, route as POST, route as PATCH, route as DELETE };
