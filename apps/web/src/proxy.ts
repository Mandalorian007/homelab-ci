import { NextResponse, type NextRequest } from "next/server";

const SESSION_COOKIES = ["better-auth.session_token", "__Secure-better-auth.session_token"];

/**
 * Optimistic check only: redirect to /sign-in when there's no session cookie.
 * Real authorization happens in getCurrentUser() and the services layer.
 */
export function proxy(request: NextRequest) {
  const hasSession = SESSION_COOKIES.some((name) => request.cookies.has(name));
  if (hasSession) return NextResponse.next();

  const { pathname, search } = request.nextUrl;
  const url = new URL("/sign-in", request.url);
  url.searchParams.set("callbackURL", pathname + search);
  return NextResponse.redirect(url);
}

export const config = {
  // Everything except the API, public docs, sign-in, Next internals and static files.
  matcher: ["/((?!api|docs|sign-in|_next|.*\\..*).*)"],
};
