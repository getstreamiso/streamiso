// The splash screen of a disc that is opening: its cover, large, over a blurred copy of itself, with its title,
// year, season and disc, and how far the opening got. The library shows it as soon as a disc is chosen, and the
// player page goes on showing it until the picture arrives, so the two look like one screen.
import { t } from "./i18n";
import type { Kind } from "./types";
import "./splash.css";

export interface SplashDisc {
  name: string;
  kind: Kind;
  cover: string;
  year?: number | string | null;
  season?: number | string | null;
  disc?: number | string | null;
  /** The cover fills its frame, cropped (the default), or shows whole. */
  coverFill?: boolean;
  /** From TMDB: a wide picture behind it, and the title's logo instead of its name. */
  backdrop?: string | null;
  logo?: string | null;
}

/** "1995 · Season 2 · Disc 1", without the parts the disc does not have. */
export function splashDetails(d: SplashDisc): string {
  const parts: string[] = [];
  if (d.year) parts.push(String(d.year));
  if (d.season !== null && d.season !== undefined && d.season !== "") parts.push(t("season", { n: String(d.season) }));
  if (d.disc !== null && d.disc !== undefined && d.disc !== "") parts.push(t("splash.disc", { n: String(d.disc) }));
  return parts.join(" · ");
}

/** The steps of opening a disc, in order. */
export const SPLASH_STEPS = ["splash.opening", "splash.connecting"] as const;

// The library hands the splash over to the player page, which shows it from its first frame, as it was and
// without its entrance again: otherwise the screen would empty and fill once more between the two pages.
const HANDED = "streamisoSplash";

export function handSplash(d: SplashDisc): void {
  try {
    sessionStorage.setItem(HANDED, JSON.stringify(d));
  } catch {
    /* no sessionStorage: the player fills it in once the server says */
  }
}

export function takeSplash(): SplashDisc | null {
  try {
    const d = sessionStorage.getItem(HANDED);
    sessionStorage.removeItem(HANDED);
    return d ? (JSON.parse(d) as SplashDisc) : null;
  } catch {
    return null;
  }
}

/** still: the splash was already on screen (handed over), so it does not come in again. */
export function DiscSplash({ disc, step, note, still }: { disc: SplashDisc | null; step: number; note?: string; still?: boolean }) {
  const details = disc ? splashDetails(disc) : "";
  return (
    <div class={"disc-splash" + (disc ? "" : " bare") + (still ? " still" : "") + (disc && disc.backdrop ? " backdrop" : "")} role="status" aria-live="polite">
      {disc && <div class="splash-bg" style={{ backgroundImage: "url(\"" + (disc.backdrop || disc.cover) + "\")" }} />}
      <div class="splash-body">
        {disc && <img class={"splash-art " + disc.kind + (disc.coverFill === false ? " whole" : "")} src={disc.cover} alt="" />}
        <div class="splash-text">
          {disc && (disc.logo
            ? <h1 class="splash-logo"><img src={disc.logo} alt={disc.name} /></h1>
            : <h1>{disc.name}</h1>)}
          {details && <p class="splash-details">{details}</p>}
          <ol class="splash-steps">
            {SPLASH_STEPS.map((key, i) => (
              <li key={key} class={i < step ? "done" : i === step ? "now" : ""}>
                <span class="mark" aria-hidden="true" />
                {t(key === "splash.connecting" && disc?.kind === "cd" ? "splash.connectingSound" : key)}
              </li>
            ))}
          </ol>
          {note && <p class="splash-note">{note}</p>}
        </div>
      </div>
    </div>
  );
}
