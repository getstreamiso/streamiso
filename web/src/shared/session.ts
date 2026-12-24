// Who is logged in. Every page but the login and the setup asks first (loadMe), so its texts come in the
// user's language; a call answered "log in first" leads back to the login (see api.ts).
import { api } from "./api";
import { setLang } from "./i18n";
import type { Lang } from "./i18n";

export type AccessKind = "dvd" | "bluray" | "cd";

export interface Me {
  id: number;
  name: string;
  admin: boolean;
  /** May edit the discs' details and covers (always, for an administrator). */
  can_edit: boolean;
  kinds: AccessKind[];
  /** "" for the browser's language. */
  lang: "" | Lang;
  created: number;
  /** The account is a Jellyfin user's, who logs in with Jellyfin's password. */
  jellyfin?: boolean;
}

/** The user, with the interface in their language. A page that gets no user is already on its way to the login. */
export async function loadMe(): Promise<Me> {
  const me = await api<Me>("/api/me");
  if (me.lang) setLang(me.lang);
  return me;
}

/** Where the login goes next: a path on this server only. */
export function nextPath(): string {
  const next = new URLSearchParams(window.location.search).get("next") || "/";
  return next.charAt(0) === "/" && next.charAt(1) !== "/" && next.charAt(1) !== "\\" ? next : "/";
}
