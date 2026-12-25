// The page of a genre, or of a person (as a disc's page: their photo, their facts, links to IMDb and TMDB and their
// biography, from TMDB): the discs of the library with it, or with them, below. It opens over the library (or a disc's page) as a step in the history, like a disc's page.
import { Fragment } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import type { Disc, PersonAnswer } from "../shared/types";
import { api } from "../shared/api";
import { pageTitle } from "../shared/pageTitle";
import { currentLang, has, t, tn } from "../shared/i18n";
import { DiscItem } from "./Cards";
import type { DiscActions } from "./Cards";
import { discTags } from "./catalog";
import { Face } from "./DiscPage";

interface Props {
  genre?: string;
  person?: number;
  discs: Disc[];
  aliases: Record<string, string>;
  actions: DiscActions;
  onClose(): void;
}

/** "25 de abril de 1940" from "1940-04-25", in the page's language. */
export function dateText(iso: string | null | undefined): string {
  if (!iso || !/^\d{4}-\d{2}-\d{2}$/.test(iso)) return iso || "";
  const [y, m, d] = iso.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString(currentLang(), { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
}

/** Whole years from one date to another (or today). */
export function yearsBetween(from: string, to?: string | null): number {
  const a = new Date(from + "T00:00:00Z");
  const b = to ? new Date(to + "T00:00:00Z") : new Date();
  let n = b.getUTCFullYear() - a.getUTCFullYear();
  if (b.getUTCMonth() < a.getUTCMonth() || (b.getUTCMonth() === a.getUTCMonth() && b.getUTCDate() < a.getUTCDate())) n--;
  return n;
}

export function BrowsePage({ genre, person, discs, aliases, actions, onClose }: Props) {
  const [who, setWho] = useState<PersonAnswer | null>(null);
  const [failed, setFailed] = useState(false);
  const [wholeBio, setWholeBio] = useState(false);
  const pageRef = useRef<HTMLDivElement>(null);
  const backRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (person === undefined) return;
    api<PersonAnswer>("/api/person/" + person).then(setWho, () => setFailed(true));
  }, [person]);

  const list = genre !== undefined
    ? discs.filter((d) => discTags(aliases, d).includes(genre))
    : who ? who.discs.map((x) => discs.find((d) => d.id === x.id)).filter((d): d is Disc => !!d) : [];

  // the first disc once there is one, else the way back
  const focused = useRef(false);
  useEffect(() => {
    if (focused.current) return;
    const first = pageRef.current?.querySelector<HTMLElement>(".card");
    if (first) {
      first.focus({ preventScroll: true }); // the person's details stay in sight
      focused.current = true;
    } else if (genre !== undefined || who || failed) {
      backRef.current?.focus();
      focused.current = true;
    }
  }, [list.length, who, failed]);

  // Escape or Back closes; the arrows go along the cards (a TV remote), up from the first row to the way back.
  function onKey(e: KeyboardEvent) {
    if (e.key === "Escape" || (e.key === "Backspace" && !(e.target as HTMLElement).closest("input, textarea, select"))) {
      e.preventDefault();
      e.stopPropagation();
      onClose();
      return;
    }
    const cards = Array.from(pageRef.current?.querySelectorAll<HTMLElement>(".card") || []);
    const i = cards.indexOf(document.activeElement as HTMLElement);
    if (i === -1 || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(e.key)) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.key === "ArrowLeft") cards[i - 1]?.focus();
    else if (e.key === "ArrowRight") cards[i + 1]?.focus();
    else {
      const here = cards[i].getBoundingClientRect();
      const row = cards.filter((c) => {
        const r = c.getBoundingClientRect();
        return e.key === "ArrowDown" ? r.top > here.top + 4 : r.top < here.top - 4;
      });
      if (!row.length) {
        if (e.key === "ArrowUp") backRef.current?.focus();
        return;
      }
      const top = e.key === "ArrowDown" ? Math.min(...row.map((c) => c.getBoundingClientRect().top)) : Math.max(...row.map((c) => c.getBoundingClientRect().top));
      const near = row.filter((c) => Math.abs(c.getBoundingClientRect().top - top) < 4)
        .sort((a, b) => Math.abs(a.getBoundingClientRect().left - here.left) - Math.abs(b.getBoundingClientRect().left - here.left));
      near[0]?.focus();
      near[0]?.scrollIntoView({ block: "nearest" });
    }
  }

  const facts: [string, string][] = [];
  if (who?.birthday) {
    facts.push([t("bp.birth"), who.deathday ? dateText(who.birthday) : t("bp.age", { date: dateText(who.birthday), age: yearsBetween(who.birthday) })]);
  }
  if (who?.deathday) {
    facts.push([t("bp.death"), who.birthday ? t("bp.ageAtDeath", { date: dateText(who.deathday), age: yearsBetween(who.birthday, who.deathday) }) : dateText(who.deathday)]);
  }
  if (who?.place_of_birth) facts.push([t("bp.birthplace"), who.place_of_birth]);
  const dept = who?.department ? (has("bp.dept." + who.department) ? t(("bp.dept." + who.department) as "bp.dept.Acting") : who.department) : "";
  const bio = (who?.biography || "").split(/\n+/).filter(Boolean);
  const long = bio.join(" ").length > 700;
  const title = genre !== undefined ? genre : who ? who.name : "";
  useEffect(() => { if (who) pageTitle(who.name); }, [who]);
  const back = (
    <button type="button" ref={backRef} class="dp-back icon" title={t("dp.back")} aria-label={t("dp.back")} onClick={onClose}>
      <svg viewBox="0 0 24 24" width="24" height="24" aria-hidden="true"><path fill="currentColor" d="M20 11H7.8l5.6-5.6L12 4l-8 8 8 8 1.4-1.4L7.8 13H20z" /></svg>
    </button>
  );
  const shelf = (genre !== undefined || who) && (
    <section class="group bp-discs">
      <h2>{t("bp.inLibrary")}<span class="count">{String(list.length)}</span></h2>
      {list.length > 0
        ? <div class="cards" role="list">{list.map((d) => <DiscItem key={d.id} d={d} aliases={aliases} actions={actions} />)}</div>
        : <p class="muted">{t("bp.none")}</p>}
    </section>
  );

  if (genre !== undefined) {
    return (
      <div class="dp browse" ref={pageRef} role="dialog" aria-labelledby="bp-title" onKeyDown={onKey}>
        {back}
        <div class="bp-body">
          <h1 id="bp-title" class="bp-genre">{genre}</h1>
          {shelf}
        </div>
      </div>
    );
  }

  return (
    <div class={"dp browse bp-person-page" + (who?.photo ? " has-backdrop" : "")} ref={pageRef} role="dialog"
      aria-labelledby="bp-title" onKeyDown={onKey}>
      <div class="dp-hero">{who?.photo && <div class="dp-blur" style={{ backgroundImage: "url(" + JSON.stringify(who.photo) + ")" }} />}</div>
      {back}
      <div class="dp-body">
        <div class="dp-cover fill bp-photo">
          {who && <Face photo={who.photo} name={who.name} lazy={false} />}
        </div>
        <div class="dp-main">
          <h1 id="bp-title">{title || (failed ? t("bp.personFailed") : t("loading"))}</h1>
          {dept && <p class="dp-facts"><span>{dept}</span></p>}
          {facts.length > 0 && <dl class="bp-facts">{facts.map(([k, v]) => <Fragment key={k}><dt>{k}</dt><dd>{v}</dd></Fragment>)}</dl>}
          {who && (
            <p class="bp-links">
              {who.imdb_id && <a href={"https://www.imdb.com/name/" + encodeURIComponent(who.imdb_id)} target="_blank" rel="noopener noreferrer">IMDb</a>}
              <a href={"https://www.themoviedb.org/person/" + who.id} target="_blank" rel="noopener noreferrer">TMDB</a>
            </p>
          )}
          {bio.length > 0 && (
            <div class={"bp-bio" + (long && !wholeBio ? " clamped" : "")}>
              {bio.map((para, i) => <p key={i}>{para}</p>)}
            </div>
          )}
          {long && <button type="button" class="bp-more" onClick={() => setWholeBio(!wholeBio)}>{t(wholeBio ? "bp.less" : "bp.more")}</button>}
        </div>
      </div>
      <div class="bp-below">
        {shelf}
        {who && <p class="muted small bp-credit">{tn("bp.discs", list.length)} · TMDB</p>}
      </div>
    </div>
  );
}
