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

export function DiscSplash({ disc, step, note }: { disc: SplashDisc | null; step: number; note?: string }) {
  const details = disc ? splashDetails(disc) : "";
  return (
    <div class={"disc-splash" + (disc ? "" : " bare")} role="status" aria-live="polite">
      {disc && <div class="splash-bg" style={{ backgroundImage: "url(\"" + disc.cover + "\")" }} />}
      <div class="splash-body">
        {disc && <img class={"splash-art " + disc.kind + (disc.coverFill === false ? " whole" : "")} src={disc.cover} alt="" />}
        <div class="splash-text">
          {disc && <h1>{disc.name}</h1>}
          {details && <p class="splash-details">{details}</p>}
          <ol class="splash-steps">
            {SPLASH_STEPS.map((key, i) => (
              <li key={key} class={i < step ? "done" : i === step ? "now" : ""}>
                <span class="mark" aria-hidden="true" />
                {t(key)}
              </li>
            ))}
          </ol>
          {note && <p class="splash-note">{note}</p>}
        </div>
      </div>
    </div>
  );
}
