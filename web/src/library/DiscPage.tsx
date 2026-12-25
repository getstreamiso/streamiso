// The page of one disc, as in Jellyfin: its backdrop across the top, the cover, the logo (or the title), the year,
// runtime, age rating and rating, the buttons (play or continue, start over, trailer, watched, favorite, edit,
// more), the tagline, synopsis and genres, a CD's tracks, and the file. It opens over the library from a card,
// and Back (the browser's, the remote's) or Escape closes it.
import { useEffect, useRef, useState } from "preact/hooks";
import type { Disc, DiscDetail } from "../shared/types";
import { api } from "../shared/api";
import { fmtTime, formatSize } from "../shared/format";
import { t, tn } from "../shared/i18n";
import type { DiscActions } from "./Cards";
import { discTags, resumeText, seenLabel } from "./catalog";

interface Props {
  disc: Disc; // kept fresh by the library after each reload
  aliases: Record<string, string>;
  actions: DiscActions;
  onClose(): void;
}

/** "2 h 17 min", "45 min". */
export function runtimeText(min: number | null | undefined): string {
  if (!min) return "";
  const h = Math.floor(min / 60);
  const m = Math.round(min % 60);
  return h ? t("dp.hours", { h, m }) : t("dp.minutes", { m });
}

function given(v: unknown): boolean {
  return v !== null && v !== undefined && v !== "";
}

const PLAY = <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path fill="currentColor" d="M8 5v14l11-7z" /></svg>;

export function DiscPage({ disc: d, aliases, actions, onClose }: Props) {
  const [tracks, setTracks] = useState<DiscDetail["tracks"]>(undefined);
  const [trailer, setTrailer] = useState(false);
  const playRef = useRef<HTMLButtonElement>(null);
  const actionsRef = useRef<HTMLDivElement>(null);
  const pageRef = useRef<HTMLDivElement>(null);
  const cd = d.kind === "cd";
  const trailerClose = useRef<HTMLButtonElement>(null);
  const trailerButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    playRef.current?.focus();
    if (pageRef.current) pageRef.current.scrollTop = 0;
    setTracks(undefined);
    if (cd) api<DiscDetail>("/api/disc/" + d.id).then((x) => setTracks(x.tracks || []), () => setTracks([]));
  }, [d.id]);

  // the trailer's close button while it shows, its own button again once it closes
  const trailerShown = useRef(false);
  useEffect(() => {
    if (trailer) trailerClose.current?.focus();
    else if (trailerShown.current) trailerButton.current?.focus();
    trailerShown.current = trailer;
  }, [trailer]);

  // Escape closes (the trailer first); the arrows go along the buttons (a TV remote).
  function onKey(e: KeyboardEvent) {
    if (e.key === "Escape" || (e.key === "Backspace" && !(e.target as HTMLElement).closest("input, textarea"))) {
      e.preventDefault();
      e.stopPropagation();
      if (trailer) setTrailer(false);
      else onClose();
      return;
    }
    const buttons = Array.from(actionsRef.current?.querySelectorAll<HTMLElement>("button") || []);
    const i = buttons.indexOf(document.activeElement as HTMLElement);
    if (i === -1) {
      if (e.key === "ArrowUp" && (document.activeElement as HTMLElement)?.closest(".dp-tracks li:first-child")) {
        e.preventDefault();
        buttons[0]?.focus();
      }
      return;
    }
    if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
      e.preventDefault();
      buttons[(i + (e.key === "ArrowRight" ? 1 : buttons.length - 1)) % buttons.length].focus();
    } else if (e.key === "ArrowDown") {
      const first = pageRef.current?.querySelector<HTMLElement>(".dp-tracks li");
      if (first) {
        e.preventDefault();
        first.focus();
      }
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      pageRef.current?.querySelector<HTMLElement>(".dp-back")?.focus();
    }
  }

  const facts: string[] = [];
  if (cd && d.artist) facts.push(d.artist);
  if (d.year) facts.push(String(d.year));
  if (given(d.season)) facts.push(t("season", { n: d.season! }));
  if (given(d.disc)) facts.push(t("splash.disc", { n: d.disc! }));
  if (cd) facts.push(tn("tracks", d.track_count));
  const runtime = runtimeText(d.runtime) || (d.duration ? runtimeText(d.duration / 60) : "");
  if (runtime) facts.push(runtime);
  const tags = discTags(aliases, d);
  const pct = d.resume && d.resume.pct !== null && d.resume.pct !== undefined ? d.resume.pct : null;

  return (
    <div id="disc-page" ref={pageRef} class={"dp" + (d.backdrop ? " has-backdrop" : "") + (cd ? " cd" : "")}
      role="dialog" aria-modal="true" aria-labelledby="dp-title" onKeyDown={onKey}>
      <div class="dp-hero" style={d.backdrop ? { backgroundImage: "url(" + JSON.stringify(d.backdrop) + ")" } : undefined}>
        {!d.backdrop && <div class="dp-blur" style={{ backgroundImage: "url(\"/api/cover/" + d.id + "?v=" + d.cover_v + "\")" }} />}
      </div>
      <button type="button" class="dp-back icon" title={t("dp.back")} aria-label={t("dp.back")} onClick={onClose}>
        <svg viewBox="0 0 24 24" width="24" height="24" aria-hidden="true"><path fill="currentColor" d="M20 11H7.8l5.6-5.6L12 4l-8 8 8 8 1.4-1.4L7.8 13H20z" /></svg>
      </button>

      <div class="dp-body">
        <div class={"dp-cover" + (d.cover_fill ? " fill" : "")}>
          <img src={"/api/cover/" + d.id + "?v=" + d.cover_v} alt="" />
          {pct !== null && <span class="progress"><span style={{ width: Math.max(3, Math.min(100, pct)) + "%" }} /></span>}
        </div>

        <div class="dp-main">
          {d.logo
            ? <h1 id="dp-title" class="dp-logo"><img src={d.logo} alt={d.title} /></h1>
            : <h1 id="dp-title">{d.title}</h1>}
          <p class="dp-facts">
            {facts.map((f, i) => <span key={i}>{f}</span>)}
            {d.age_rating && <span class="dp-age" title={t("dp.ageRating")}>{d.age_rating}</span>}
            {typeof d.rating === "number" && d.rating > 0 && <span class="dp-rating" title={t("dp.rating")}>★ {d.rating.toFixed(1)}</span>}
            <span class="dp-kind">{cd ? "CD" : d.format === "bluray" ? "Blu-ray" : "DVD"}</span>
            {d.watched && <span class="dp-seen">✓ {seenLabel(d)}</span>}
          </p>

          <div class="dp-actions" ref={actionsRef}>
            <button type="button" ref={playRef} class="primary dp-play" onClick={() => actions.play(d, !!d.resume)}>
              {PLAY}{d.resume ? resumeText(d) : t(cd ? "dm.listen" : "dm.play")}
            </button>
            {d.resume && <button type="button" onClick={() => actions.play(d, false)}>{t("card.startOver")}</button>}
            {d.trailer && <button type="button" ref={trailerButton} onClick={() => setTrailer(true)}>{t("dp.trailer")}</button>}
            <button type="button" class="icon" aria-pressed={d.watched ? "true" : "false"}
              title={t(cd ? (d.watched ? "card.unmark.cd" : "card.mark.cd") : (d.watched ? "card.unmark.dvd" : "card.mark.dvd"))}
              aria-label={seenLabel(d)} onClick={() => actions.toggleWatched(d)}>✓</button>
            <button type="button" class="icon" aria-pressed={d.favorite ? "true" : "false"}
              title={t(d.favorite ? "dm.unfavorite" : "dm.favorite")} aria-label={t("dm.isFavorite")}
              onClick={() => actions.toggleFavorite(d)}>♥</button>
            {actions.edit && (
              <button type="button" class="icon" title={t("dm.editMetadata")} aria-label={t("dm.editMetadata")} onClick={() => actions.edit!(d)}>
                <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true"><path fill="currentColor" d="M3 17.25V21h3.75L17.81 9.94l-3.75-3.75L3 17.25zM20.71 7.04a1 1 0 0 0 0-1.41l-2.34-2.34a1 1 0 0 0-1.41 0l-1.83 1.83 3.75 3.75 1.83-1.83z" /></svg>
              </button>
            )}
            <button type="button" class="icon" aria-haspopup="menu" title={t("dm.more")} aria-label={t("dm.moreOf", { title: d.title })}
              onClick={(e) => actions.menu(d, e.currentTarget as HTMLElement, false)}>⋮</button>
          </div>

          {d.tagline && <p class="dp-tagline">{d.tagline}</p>}
          {d.synopsis && <p class="dp-synopsis">{d.synopsis}</p>}
          {tags.length > 0 && (
            <p class="dp-genres"><span class="muted">{t("ed.genres")}</span> {tags.join(", ")}</p>
          )}

          {cd && tracks && tracks.length > 0 && (
            <ol class="dp-tracks">
              {tracks.map((tr) => (
                <li key={tr.n} tabIndex={-1}>
                  <span class="n">{tr.n}</span>
                  <span class="tt">{tr.title}{tr.artist && tr.artist !== d.artist ? <span class="muted"> · {tr.artist}</span> : null}</span>
                  <span class="d">{tr.length ? fmtTime(tr.length) : ""}</span>
                </li>
              ))}
            </ol>
          )}

          <p class="dp-file muted small">
            {d.rel}{d.label ? " · " + t("ed.label", { label: d.label }) : ""} · {formatSize(d.size)}
          </p>
        </div>
      </div>

      {trailer && d.trailer && (
        <div class="dp-trailer" role="dialog" aria-label={t("dp.trailer")} onClick={() => setTrailer(false)}>
          <iframe
            src={"https://www.youtube-nocookie.com/embed/" + encodeURIComponent(d.trailer) + "?autoplay=1&rel=0"}
            title={t("dp.trailer")}
            allow="autoplay; encrypted-media; fullscreen"
            allowFullScreen
          />
          <button type="button" class="dp-trailer-close icon" aria-label={t("dp.closeTrailer")} title={t("dp.closeTrailer")}
            ref={trailerClose} onClick={() => setTrailer(false)}>✕</button>
        </div>
      )}
    </div>
  );
}
