// The page of one disc, as in Jellyfin: its backdrop across the top, the cover, the logo (or the title), the year,
// runtime, age rating and rating, the buttons (play or continue, start over, trailer, watched, favorite, edit), the
// tagline, synopsis and genres, a CD's tracks or a DVD's titles, its cast and crew along a row, and the file. It opens over the library from a card,
// and Back (the browser's, the remote's) or Escape closes it.
import { useEffect, useRef, useState } from "preact/hooks";
import type { Disc, DiscDetail, DiscLangs, DVDEpisodes, DVDTitle, PersonRef } from "../shared/types";
import { api, json } from "../shared/api";
import { SaveButton, useSave } from "../shared/SaveButton";
import { fmtTime, formatSize } from "../shared/format";
import { currentLang, t, tn } from "../shared/i18n";
import type { DiscActions } from "./Cards";
import { discTags, resumeText, seenLabel } from "./catalog";
import { Shelf } from "./Shelf";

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

/** A language's name in the page's language: "Português", "English"; the code when the browser does not know it. */
function langName(code: string): string {
  if (!code) return t("dp.langUnknown");
  try {
    const name = new Intl.DisplayNames([currentLang()], { type: "language" }).of(code);
    return name ? name.charAt(0).toUpperCase() + name.slice(1) : code;
  } catch {
    return code;
  }
}

/** "2.0", "5.1": a sound track's channels as a disc's box says them. */
function channelsText(n: number): string {
  if (n >= 6) return (n - 1) + ".1";
  if (n === 1) return "1.0";
  return n + ".0";
}

/** A track's kind (a commentary...), in brackets, or nothing. */
function kindText(kind: string): string {
  return kind ? " (" + t(("dp.kind." + kind) as "dp.kind.commentary") + ")" : "";
}

/** The titles that are worth listing as extras: half a minute or more (shorter are menus' loops), and not the film,
 * an episode, the title that plays the episodes, or an easter egg (listed apart). */
export function extraTitles(titles: DVDTitle[], main: number, episodes: DVDEpisodes | null): DVDTitle[] {
  const taken = new Set<number>();
  if (episodes && episodes.list.length) {
    episodes.list.forEach((x) => taken.add(x.title));
    taken.add(episodes.play_all);
  } else {
    taken.add(main);
  }
  return titles.filter((x) => !taken.has(x.n) && x.duration >= 30 && !x.egg);
}

/** The titles that look like easter eggs, but not those already listed as episodes. */
export function eggTitles(titles: DVDTitle[], episodes: DVDEpisodes | null): DVDTitle[] {
  const taken = new Set((episodes?.list || []).map((x) => x.title));
  return titles.filter((x) => x.egg && !taken.has(x.n));
}

/** "AP" for Al Pacino: the face of someone with no photo. */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  return ((words[0]?.[0] || "") + (words.length > 1 ? words[words.length - 1][0] : "")).toUpperCase();
}

/** A person's photo, or their initials when they have none or it does not load. */
export function Face({ photo, name, lazy = true }: { photo: string | null; name: string; lazy?: boolean }) {
  const [broken, setBroken] = useState(false);
  useEffect(() => setBroken(false), [photo]);
  return photo && !broken
    ? <img src={photo} alt="" loading={lazy ? "lazy" : undefined} onError={() => setBroken(true)} />
    : <span aria-hidden="true">{initials(name)}</span>;
}

function given(v: unknown): boolean {
  return v !== null && v !== undefined && v !== "";
}

const PLAY = <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path fill="currentColor" d="M8 5v14l11-7z" /></svg>;

export function DiscPage({ disc: d, aliases, actions, onClose }: Props) {
  const [tracks, setTracks] = useState<DiscDetail["tracks"]>(undefined);
  const [dvd, setDvd] = useState<DiscDetail["dvd"]>(undefined);
  const [langs, setLangs] = useState<{ chosen: DiscLangs; defaults: DiscLangs } | null>(null);
  const [people, setPeople] = useState<PersonRef[]>([]);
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
    setDvd(undefined);
    setLangs(null);
    setPeople([]);
    api<DiscDetail>("/api/disc/" + d.id).then((x) => {
      setTracks(x.tracks || []);
      setDvd(x.dvd);
      setLangs(x.langs && x.default_langs ? { chosen: x.langs, defaults: x.default_langs } : null);
      setPeople(x.people || []);
    }, () => setTracks([]));
  }, [d.id]);

  // while the chapters' stills are being made, they show as they come
  useEffect(() => {
    if (!dvd || dvd.thumbs_pending === 0) return;
    const timer = setTimeout(() => {
      api<DiscDetail>("/api/disc/" + d.id).then((x) => setDvd(x.dvd), () => undefined);
    }, 3000);
    return () => clearTimeout(timer);
  }, [dvd, d.id]);

  // the trailer's close button while it shows, its own button again once it closes
  const trailerShown = useRef(false);
  useEffect(() => {
    if (trailer) trailerClose.current?.focus();
    else if (trailerShown.current) trailerButton.current?.focus();
    trailerShown.current = trailer;
  }, [trailer]);

  // Escape closes (the trailer first); the arrows go along the buttons (a TV remote).
  function onKey(e: KeyboardEvent) {
    if (e.key === "Escape" || (e.key === "Backspace" && !(e.target as HTMLElement).closest("input, textarea, select"))) {
      e.preventDefault();
      e.stopPropagation();
      if (trailer) setTrailer(false);
      else onClose();
      return;
    }
    const buttons = Array.from(actionsRef.current?.querySelectorAll<HTMLElement>("button") || []);
    const i = buttons.indexOf(document.activeElement as HTMLElement);
    if (i === -1) {
      const items = Array.from(pageRef.current?.querySelectorAll<HTMLElement>(".dp-item") || []);
      const here = document.activeElement as HTMLElement;
      const j = items.indexOf(here);
      if (j === -1) return;
      const row = here.closest(".shelf-row");
      if (row && (e.key === "ArrowLeft" || e.key === "ArrowRight")) { // along the row
        e.preventDefault();
        const next = items[j + (e.key === "ArrowRight" ? 1 : -1)];
        if (next && next.closest(".shelf-row") === row) {
          next.focus();
          next.scrollIntoView({ block: "nearest", inline: "nearest", behavior: "smooth" });
        }
      } else if (e.key === "ArrowUp" || e.key === "ArrowDown") {
        e.preventDefault();
        // a row counts as one step: up from it is what comes before, down into it its first
        const down = e.key === "ArrowDown";
        let k = j + (down ? 1 : -1);
        while (row && items[k] && items[k].closest(".shelf-row") === row) k += down ? 1 : -1;
        let next = items[k];
        const into = next?.closest(".shelf-row");
        if (next && into && !down) next = into.querySelector<HTMLElement>(".dp-item") || next;
        if (next) {
          next.focus();
          next.scrollIntoView({ block: "nearest", inline: "nearest" });
        } else if (!down) buttons[0]?.focus();
      }
      return;
    }
    if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
      e.preventDefault();
      buttons[(i + (e.key === "ArrowRight" ? 1 : buttons.length - 1)) % buttons.length].focus();
    } else if (e.key === "ArrowDown") {
      const first = pageRef.current?.querySelector<HTMLElement>(".dp-item");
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
      role="dialog" aria-labelledby="dp-title" onKeyDown={onKey}>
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
          </div>

          {d.tagline && <p class="dp-tagline">{d.tagline}</p>}
          {d.synopsis && <p class="dp-synopsis">{d.synopsis}</p>}
          {tags.length > 0 && (
            <p class="dp-genres"><span class="muted">{t("ed.genres")}</span>{" "}
              {tags.map((g, i) => (
                <span key={g}>{i > 0 && ", "}<button type="button" class="dp-genre" onClick={() => actions.openGenre(g)}>{g}</button></span>
              ))}
            </p>
          )}

          {cd && tracks && tracks.length > 0 && (
            <ol class="dp-tracks">
              {tracks.map((tr) => (
                <li key={tr.n} tabIndex={-1} class="dp-item">
                  <span class="n">{tr.n}</span>
                  <span class="tt">{tr.title}{tr.artist && tr.artist !== d.artist ? <span class="muted"> · {tr.artist}</span> : null}</span>
                  <span class="d">{tr.length ? fmtTime(tr.length) : ""}</span>
                </li>
              ))}
            </ol>
          )}

          {dvd && <DVDSections id={d.id} dvd={dvd} langs={langs} editable={!!actions.edit} onSaved={setDvd}
            play={(title, chapter) => actions.play(d, false, { title, chapter })} />}

        </div>
      </div>

      <div class="dp-below">
        {people.length > 0 && (
          <Shelf title={t("dp.people")} class="dp-people">
            {people.map((p) => (
              <li key={p.kind + p.id}>
                <button type="button" class="dp-item dp-person" onClick={() => actions.openPerson(p.id)}>
                  <span class="dp-face"><Face photo={p.photo} name={p.name} /></span>
                  <span class="dp-pname">{p.name}</span>
                  <span class="dp-prole muted">{p.kind === "cast" ? p.role : t(p.kind === "director" ? "dp.director" : "dp.creator")}</span>
                </button>
              </li>
            ))}
          </Shelf>
        )}
        <p class="dp-file muted small">
          {d.rel}{d.label ? " · " + t("ed.label", { label: d.label }) : ""} · {formatSize(d.size)}
        </p>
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

interface SectionsProps {
  id: string;
  dvd: NonNullable<DiscDetail["dvd"]>;
  langs: { chosen: DiscLangs; defaults: DiscLangs } | null;
  editable: boolean; // the user may number the episodes by hand
  onSaved(dvd: DiscDetail["dvd"]): void;
  play(title: number, chapter?: number): void;
}

/** A row of a list of titles: its number, its still (undefined: none shown; "": not made yet), its name, its length,
 * and what it plays. */
function TitleRow({ n, thumb, name, sub, length, label, onPlay }: {
  n: string | number; thumb?: string; name: string; sub?: string; length: number; label: string; onPlay(): void;
}) {
  return (
    <li>
      <button type="button" class="dp-item" onClick={onPlay} aria-label={label}>
        <span class="n">{n}</span>
        {thumb !== undefined && <span class="dp-thumb">{thumb && <img src={thumb} alt="" loading="lazy" />}</span>}
        <span class="tt">{name}{sub && <span class="dp-sub muted">{sub}</span>}</span>
        <span class="d">{fmtTime(length)}</span>
      </button>
    </li>
  );
}

/** A DVD's episodes (a series) or chapters (of its main title), its other titles (the extras), the titles that look
 * like easter eggs, and what its picture, sound and subtitles are. */
function DVDSections({ id, dvd, langs, editable, onSaved, play }: SectionsProps) {
  const [fixing, setFixing] = useState(false);
  const main = dvd.titles.find((x) => x.n === dvd.main);
  const eps = dvd.episodes;
  const extras = extraTitles(dvd.titles, dvd.main, eps);
  const eggs = eggTitles(dvd.titles, eps);
  if (!main) return null;
  const v = main.video;
  const video = [v.codec, v.standard, v.aspect, v.width && v.height ? v.width + "×" + v.height : ""].filter(Boolean).join(" · ");
  // the chapters, numbered as the disc numbers them, but not one that starts in the last seconds (a few discs end so)
  const chapters = main.chapters.map((at, i) => ({ n: i + 1, at })).filter((c) => c.n === 1 || c.at < main.duration - 3);
  const series = !!eps && (eps.list.length > 0 || editable);
  // a title's still: shown once any is made or some are coming, else none (no ffmpeg on the server)
  const stills = Object.keys(dvd.thumbs).length > 0 || dvd.thumbs_pending > 0;
  const still = (title: number, chapter = 1) => (stills ? dvd.thumbs["t" + title + "c" + chapter] || "" : undefined);
  return (
    <>
      {dvd.thumbs_pending > 0 && <p class="muted small dp-thumbs-note">{t("dp.thumbsComing", { n: dvd.thumbs_pending })}</p>}
      {series && eps && (
        <section class="dp-section dp-episodes">
          <h2>
            {t("dp.episodes")}
            {eps.by_hand && <span class="muted small"> · {t("dp.byHand")}</span>}
            {eps.play_all > 0 && !fixing && (
              <button type="button" class="small" onClick={() => play(eps.play_all)}>{t("dp.playAll")}</button>
            )}
            {editable && !fixing && (
              <button type="button" class="small" onClick={() => setFixing(true)}>{t("dp.fixEpisodes")}</button>
            )}
          </h2>
          {fixing
            ? <FixEpisodes id={id} dvd={dvd} onDone={(next) => { if (next) onSaved(next); setFixing(false); }} />
            : eps.list.length > 0
              ? (
                <ol class="dp-tracks dp-episode-list">
                  {eps.list.map((x) => {
                    const name = x.name || t("dp.episode", { n: x.episode });
                    return (
                      <TitleRow key={x.title + ":" + x.episode} n={x.episode} thumb={still(x.title)} name={name} sub={x.overview} length={x.duration}
                        label={t("dp.playEpisode", { n: x.episode, name })} onPlay={() => play(x.title)} />
                    );
                  })}
                </ol>
              )
              : <p class="muted">{t("dp.noEpisodes")}</p>}
        </section>
      )}
      {!(eps && eps.list.length > 0) && chapters.length > 1 && (
        <section class="dp-section">
          <h2>{t("dp.chapters")}</h2>
          <ol class="dp-tracks dp-chapters">
            {chapters.map(({ n, at }) => (
              <TitleRow key={n} n={n} thumb={still(main.n, n)} name={t("dp.chapter", { n })} length={at} label={t("dp.playChapter", { n, at: fmtTime(at) })}
                onPlay={() => play(main.n, n)} />
            ))}
          </ol>
        </section>
      )}
      {extras.length > 0 && (
        <section class="dp-section">
          <h2>{t("dp.extras")}</h2>
          <ol class="dp-tracks dp-titles">
            {extras.map((x) => (
              <TitleRow key={x.n} n={x.n} thumb={still(x.n)} name={t("dp.title", { n: x.n })} sub={x.angles > 1 ? tn("dp.angles", x.angles) : ""}
                length={x.duration} label={t("dp.playTitle", { n: x.n, length: fmtTime(x.duration) })} onPlay={() => play(x.n)} />
            ))}
          </ol>
        </section>
      )}
      {eggs.length > 0 && (
        <section class="dp-section dp-eggs">
          <h2>{t("dp.eggs")}</h2>
          <p class="muted small">{t("dp.eggsNote")}</p>
          <ol class="dp-tracks">
            {eggs.map((x) => (
              <TitleRow key={x.n} n={x.n} thumb={still(x.n)} name={t("dp.title", { n: x.n })} sub={t(("dp.egg." + x.egg) as "dp.egg.unreferenced")}
                length={x.duration} label={t("dp.playTitle", { n: x.n, length: fmtTime(x.duration) })} onPlay={() => play(x.n)} />
            ))}
          </ol>
        </section>
      )}
      {langs && (main.audio.length > 1 || main.subtitles.length > 0) && <LangChoice id={id} main={main} {...langs} />}
      <section class="dp-section dp-tech">
        <h2>{t("dp.tech")}</h2>
        <dl>
          {video && <><dt>{t("dp.video")}</dt><dd>{video}</dd></>}
          {main.audio.length > 0 && <><dt>{t("dp.audio")}</dt><dd><ul>
            {main.audio.map((a, i) => <li key={i}>{langName(a.lang)} · {a.codec} {channelsText(a.channels)}{kindText(a.kind)}</li>)}
          </ul></dd></>}
          {main.subtitles.length > 0 && <><dt>{t("dp.subtitles")}</dt><dd><ul>
            {main.subtitles.map((s, i) => <li key={i}>{langName(s.lang)}{kindText(s.kind)}</li>)}
          </ul></dd></>}
          {main.angles > 1 && <><dt>{t("dp.anglesLabel")}</dt><dd>{main.angles}</dd></>}
        </dl>
      </section>
    </>
  );
}

/** The audio and subtitle languages the disc opens with, for this user: the default (the settings', or the disc's
 * own), or one of the main title's. Each choice is kept at once. */
function LangChoice({ id, main, chosen, defaults }: { id: string; main: DVDTitle; chosen: DiscLangs; defaults: DiscLangs }) {
  const [cur, setCur] = useState(chosen);
  useEffect(() => setCur(chosen), [chosen.audio, chosen.subtitles]);
  const save = useSave();
  const list = (codes: string[], keep: string) => {
    const out = [...new Set(codes.filter(Boolean))];
    if (keep && keep !== "off" && !out.includes(keep)) out.push(keep); // chosen in another title
    return out;
  };
  const audio = list(main.audio.map((a) => a.lang), cur.audio);
  const subs = list(main.subtitles.map((s) => s.lang), cur.subtitles);
  const dflt = (code: string) =>
    t("dp.langDefault", { lang: code === "" ? t("dp.langByDisc") : code === "off" ? t("dp.subsOff") : langName(code) });

  function choose(next: DiscLangs) {
    const before = cur;
    setCur(next);
    save.run(() => api("/api/disc/" + id + "/langs", json("PUT", next))).then((ok) => { if (!ok) setCur(before); });
  }

  return (
    <section class="dp-section dp-langs">
      <h2>{t("dp.langs")}</h2>
      <div class="dp-lang-row">
        <label>
          <span>{t("dp.audio")}</span>
          <select value={cur.audio} onChange={(ev) => choose({ ...cur, audio: (ev.target as HTMLSelectElement).value })}>
            <option value="">{dflt(defaults.audio)}</option>
            {audio.map((c) => <option key={c} value={c}>{langName(c)}</option>)}
          </select>
        </label>
        <label>
          <span>{t("dp.subtitles")}</span>
          <select value={cur.subtitles} onChange={(ev) => choose({ ...cur, subtitles: (ev.target as HTMLSelectElement).value })}>
            <option value="">{dflt(defaults.subtitles)}</option>
            <option value="off">{t("dp.subsOff")}</option>
            {subs.map((c) => <option key={c} value={c}>{langName(c)}</option>)}
          </select>
        </label>
        <span class={"dp-lang-state " + save.state} role="status">
          {save.state === "ok" ? t("acc.saved") : save.state === "fail" ? t("ed.saveFailed") : ""}
        </span>
      </div>
      <p class="muted small">{t("dp.langsNote")}</p>
    </section>
  );
}

/** Numbering a series disc's titles by hand: an episode (or none) for each title of two minutes or more. */
function FixEpisodes({ id, dvd, onDone }: { id: string; dvd: NonNullable<DiscDetail["dvd"]>; onDone(next?: DiscDetail["dvd"]): void }) {
  const eps = dvd.episodes!;
  const numbered = new Map(eps.list.map((x) => [x.title, x.episode]));
  const titles = dvd.titles.filter((x) => x.duration >= 120 || numbered.has(x.n));
  const [chosen, setChosen] = useState<Record<number, number>>(() =>
    Object.fromEntries(titles.map((x) => [x.n, numbered.get(x.n) || 0])));
  const save = useSave();
  const reset = useSave();
  const first = useRef<HTMLSelectElement>(null);
  useEffect(() => first.current?.focus(), []);

  async function send(body: unknown, which: ReturnType<typeof useSave>) {
    let next: DiscDetail | undefined;
    const ok = await which.run(async () => {
      next = await api<DiscDetail>("/api/disc/" + id + "/episodes", json("PUT", body));
    });
    if (ok && next) setTimeout(() => onDone(next!.dvd), 700);
  }

  return (
    <form class="dp-fix" onSubmit={(ev) => {
      ev.preventDefault();
      send({ titles: Object.fromEntries(Object.entries(chosen).map(([k, v]) => [k, v])) }, save);
    }}>
      <ol class="dp-fix-list">
        {titles.map((x, i) => (
          <li key={x.n}>
            <label for={"fix-" + x.n}>{t("dp.title", { n: x.n })} <span class="muted">{fmtTime(x.duration)}</span></label>
            <select id={"fix-" + x.n} ref={i === 0 ? first : undefined} value={chosen[x.n]}
              onChange={(ev) => setChosen({ ...chosen, [x.n]: Number((ev.target as HTMLSelectElement).value) })}>
              <option value={0}>{t("dp.notEpisode")}</option>
              {eps.season.map((s) => <option key={s.n} value={s.n}>{s.n + (s.name ? " · " + s.name : "")}</option>)}
              {chosen[x.n] > 0 && !eps.season.some((s) => s.n === chosen[x.n]) &&
                <option value={chosen[x.n]}>{chosen[x.n]}</option>}
            </select>
          </li>
        ))}
      </ol>
      <div class="dp-fix-actions actions">
        <SaveButton state={save.state} />
        {eps.by_hand && (
          <button type="button" class={"save-btn " + reset.state} disabled={reset.state === "busy"}
            onClick={() => send({ titles: {} }, reset)}>
            <span class="save-label">{t("dp.autoEpisodes")}</span>
          </button>
        )}
        <button type="button" onClick={() => onDone()}>{t("cancel")}</button>
      </div>
    </form>
  );
}
