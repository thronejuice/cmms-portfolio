/** Only a page of this site, never another address that somebody put in the link. */
export function safeNext(next: string | undefined, origin: string) {
  try { const u = new URL(next ?? "/", origin); return u.origin === origin && u.pathname !== "/login" && !u.pathname.startsWith("//") /* a path like that names a host */ ? u.pathname + u.search : "/"; } catch { return "/"; }
}
