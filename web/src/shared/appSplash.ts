// The app's splash screen (in index.html): it goes once the library is there. Shown for a moment at least, so
// that it does not flash, but no longer than the library takes: who opens StreamISO every day is not kept
// waiting.

/** The least time the splash stays, from the page's start. */
export const SPLASH_MIN_MS = 700;

export function hideAppSplash(now: number = performance.now()): void {
  const el = document.getElementById("app-splash");
  if (!el || el.classList.contains("gone")) return;
  setTimeout(() => {
    el.classList.add("gone");
    setTimeout(() => el.remove(), 400);
  }, Math.max(0, SPLASH_MIN_MS - now));
}
