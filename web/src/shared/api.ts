// Calls to the catalog's API. An error answer is {"error": message, "code": ..., "params": {...}} (docs/API.md):
// the page shows the code's text in its own language, or the API's message for a code it does not know.
import { has, t } from "./i18n";

/** The player session the pages play in: there is one player (see docs/API.md, Sessions). */
export const SESSION = "/api/sessions/main";

export class ApiError extends Error {
  constructor(message: string, readonly code: string, readonly params: Record<string, string | number>) {
    super(message);
  }
}

export async function api<T>(path: string, opts?: RequestInit): Promise<T> {
  const r = await fetch(path, opts);
  let data: any = {};
  try {
    data = await r.json();
  } catch {
    /* no JSON body */
  }
  if (r.status === 401 && data && (data.code === "login_required" || data.code === "setup_required")) {
    // the session ended (or there is no account yet): to the login, then back here
    window.location.href = data.code === "setup_required"
      ? "/setup"
      : "/login?next=" + encodeURIComponent(window.location.pathname + window.location.search);
    return new Promise<T>(() => {}); // the page is leaving
  }
  if (!r.ok) throw new ApiError((data && data.error) || "HTTP " + r.status, (data && data.code) || "", (data && data.params) || {});
  return data as T;
}

export function json(method: string, body: unknown): RequestInit {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
}

/** The text of an error answer {"error", "code", "params"} in the page's language; "" when it has none. */
export function answerText(body: { error?: string; code?: string; params?: Record<string, string | number> } | null | undefined): string {
  if (!body) return "";
  const key = "err." + (body.code || "");
  if (body.code && has(key)) {
    const params: Record<string, string | number> = { ...(body.params || {}) };
    const field = "field." + params.field;
    if (params.field !== undefined) params.field = has(field) ? t(field) : String(params.field);
    return t(key, params);
  }
  return body.error || "";
}

/** What to tell the user about a failed call: the API's error, else the fallback. */
export function errorText(err: unknown, fallback: string): string {
  if (err instanceof ApiError) return answerText({ error: err.message, code: err.code, params: err.params }) || fallback;
  return err instanceof Error && err.message ? err.message : fallback;
}
