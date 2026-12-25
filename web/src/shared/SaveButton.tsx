// A Save button that answers in itself: a spinner while saving (for a moment at least, so that a quick save is
// still seen), then green with a check if it worked or red with a cross if not, and back to normal after a while.
import { useEffect, useRef, useState } from "preact/hooks";
import { t } from "./i18n";

export type SaveState = "idle" | "busy" | "ok" | "fail";

/** The least time the spinner shows, and how long the green or the red stays. */
export const SAVE_BUSY_MS = 600;
export const SAVE_OK_MS = 1600;
export const SAVE_FAIL_MS = 2600;

const wait = (ms: number) => new Promise<void>((done) => setTimeout(done, ms));

/** The state of one Save button, and run(), which saves through it: it returns whether the work succeeded. */
export function useSave() {
  const [state, setState] = useState<SaveState>("idle");
  const timer = useRef(0);
  useEffect(() => () => clearTimeout(timer.current), []);

  async function run(work: () => Promise<unknown>): Promise<boolean> {
    clearTimeout(timer.current);
    setState("busy");
    const start = Date.now();
    let ok = true;
    try {
      await work();
    } catch {
      ok = false;
    }
    const left = SAVE_BUSY_MS - (Date.now() - start);
    if (left > 0) await wait(left);
    setState(ok ? "ok" : "fail");
    timer.current = window.setTimeout(() => setState("idle"), ok ? SAVE_OK_MS : SAVE_FAIL_MS);
    return ok;
  }

  return { state, run };
}

export function SaveButton({ state, label, id }: { state: SaveState; label?: string; id?: string }) {
  return (
    <button id={id} type="submit" class={"primary save-btn " + state} disabled={state === "busy"} aria-busy={state === "busy"}>
      <span class="save-label">{label || t("save")}</span>
      <span class="save-mark" aria-hidden="true">
        {state === "busy" && <span class="save-spin" />}
        {state === "ok" && <svg viewBox="0 0 24 24" width="22" height="22"><path fill="currentColor" d="M9 16.17 4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z" /></svg>}
        {state === "fail" && <svg viewBox="0 0 24 24" width="22" height="22"><path fill="currentColor" d="M19 6.41 17.59 5 12 10.59 6.41 5 5 6.41 10.59 12 5 17.59 6.41 19 12 13.41 17.59 19 19 17.59 13.41 12z" /></svg>}
      </span>
      <span class="visually-hidden" role="status">{state === "ok" ? t("acc.saved") : state === "fail" ? t("ed.saveFailed") : ""}</span>
    </button>
  );
}
