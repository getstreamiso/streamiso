// The cards: one disc, or a group of discs (a season, a film on several discs).
import type { Disc, StartAt } from "../shared/types";
import { formatSize } from "../shared/format";
import type { Group } from "./catalog";
import { t, tn } from "../shared/i18n";
import { discTags, groupHeading, resumeText, seasonOf, seenLabel, subText } from "./catalog";
import type { MenuEntry } from "./Menu";

export interface DiscActions {
  /** Opens the disc's page. */
  open(d: Disc): void;
  /** Opens the page of a genre (a tag), or of a person (TMDB's id). */
  openGenre(tag: string): void;
  openPerson(id: number): void;
  /** start: a DVD's title and chapter, instead of where it was left */
  play(d: Disc, resume: boolean, start?: StartAt): void;
  toggleWatched(d: Disc): void;
  toggleFavorite(d: Disc): void;
  /** null when the user may not edit the discs' details */
  edit: ((d: Disc) => void) | null;
  forgetResume(d: Disc): void;
  /** Opens a disc's menu under the button (inProgress: from the "Continue watching" section; back: what gets
   * the focus when it closes, if not the button). */
  menu(d: Disc, anchor: HTMLElement, inProgress: boolean, back?: HTMLElement): void;
}

/** What a disc's menu holds. */
export function discMenu(d: Disc, actions: DiscActions, inProgress: boolean): MenuEntry[] {
  const cd = d.kind === "cd";
  const out: MenuEntry[] = [];
  if (d.resume) {
    out.push({ label: resumeText(d), run: () => actions.play(d, true) });
    out.push({ label: t("card.startOver"), run: () => actions.play(d, false) });
  } else {
    out.push({ label: t(cd ? "dm.listen" : "dm.play"), run: () => actions.play(d, false) });
  }
  out.push({
    label: t(cd ? (d.watched ? "card.unmark.cd" : "card.mark.cd") : (d.watched ? "card.unmark.dvd" : "card.mark.dvd")),
    divided: true,
    run: () => actions.toggleWatched(d),
  });
  out.push({ label: t(d.favorite ? "dm.unfavorite" : "dm.favorite"), run: () => actions.toggleFavorite(d) });
  if (d.resume && inProgress) {
    out.push({ label: t(cd ? "card.leaveContinue.cd" : "card.leaveContinue.dvd"), run: () => actions.forgetResume(d) });
  }
  const edit = actions.edit;
  if (edit) out.push({ label: t("dm.editMetadata"), divided: true, run: () => edit(d) });
  return out;
}

function Cover({ id, v, fill, children }: { id: string; v: number; fill: boolean; children?: any }) {
  const url = "/api/cover/" + id + "?v=" + v;
  return (
    <span class={"cover" + (fill ? " fill" : "")}>
      <img class="bg" alt="" loading="lazy" src={url} />
      <img class="fg" alt="" loading="lazy" src={url} />
      {children}
    </span>
  );
}

/** inProgress: the card is in the "Continue watching" section, which gives it a button to leave it. */
/** A disc's card. inGroup: the key of the season it shows in, opened on the page (its discs follow its card). */
export function DiscItem({ d, aliases, actions, inProgress, inGroup }: {
  d: Disc; aliases: Record<string, string>; actions: DiscActions; inProgress?: boolean; inGroup?: string;
}) {
  const pct = d.resume && d.resume.pct !== null && d.resume.pct !== undefined ? d.resume.pct : null;
  return (
    <div class={"item" + (d.watched ? " watched" : "") + (d.kind === "cd" ? " cd" : "") + (inGroup ? " in-group" : "")} data-id={d.id}
      data-in-group={inGroup} role="listitem">
      <button
        type="button"
        class="card"
        title={d.title + (d.synopsis ? "\n\n" + d.synopsis.slice(0, 300) : "") + "\n\n" + formatSize(d.size) + " · " + t("card.keys")}
        onClick={() => actions.open(d)}
      >
        <Cover id={d.id} v={d.cover_v} fill={d.cover_fill}>
          {pct !== null && (
            <span class="progress"><span style={{ width: Math.max(3, Math.min(100, pct)) + "%" }} /></span>
          )}
          <span class="badges">
            <span class="kindtag">{d.kind === "cd" ? "🎵 CD" : d.format === "bluray" ? "💿 Blu-ray" : "🎞️ DVD"}</span>
            {d.favorite && <span class="fav" aria-label={t("dm.isFavorite")}>♥</span>}
            <span class="ribbon">{"✓ " + seenLabel(d)}</span>
          </span>
        </Cover>
        <span class="title">{d.title}</span>
        <span class="sub">{subText(d) || formatSize(d.size)}</span>
        {d.genres.length > 0 && <span class="genres">{discTags(aliases, d).slice(0, 3).join(" · ")}</span>}
        {d.resume && <span class="resume">{"▶ " + resumeText(d)}</span>}
      </button>
      <span class="card-play-area"><button
        type="button"
        class="card-play"
        tabIndex={-1}
        title={d.resume ? resumeText(d) : t(d.kind === "cd" ? "dm.listen" : "dm.play")}
        aria-label={(d.resume ? resumeText(d) : t(d.kind === "cd" ? "dm.listen" : "dm.play")) + ": " + d.title}
        onClick={(e) => {
          e.stopPropagation();
          actions.play(d, !!d.resume);
        }}
      ><svg viewBox="0 0 24 24" width="26" height="26" aria-hidden="true"><path fill="currentColor" d="M8 5v14l11-7z" /></svg></button></span>
      <button
        type="button"
        class="more"
        aria-haspopup="menu"
        title={t("dm.more")}
        aria-label={t("dm.moreOf", { title: d.title })}
        onClick={(e) => {
          e.stopPropagation();
          actions.menu(d, e.currentTarget as HTMLElement, !!inProgress);
        }}
      >⋮</button>
    </div>
  );
}

/** A season's card (or a film's on several discs). A click opens its discs right after it, on the page; another
 * closes them (expanded: they show). */
export function GroupItem({ g, aliases, open, expanded }: { g: Group; aliases: Record<string, string>; open(key: string): void; expanded: boolean }) {
  const first = g.discs[0];
  const watched = g.discs.every((d) => d.watched);
  const resumed = g.discs.find((d) => d.resume) || null;
  const seen = g.discs.filter((d) => d.watched).length;
  const rs = resumed ? seasonOf(resumed) : null;
  return (
    <div class={"item stack" + (watched ? " watched" : "") + (expanded ? " open" : "")} data-group={g.key} role="listitem">
      <button
        type="button"
        class="card"
        aria-expanded={expanded}
        title={groupHeading(g) + " · " + tn("discs", g.discs.length) + (first.synopsis ? "\n\n" + first.synopsis.slice(0, 300) : "")}
        onClick={() => open(g.key)}
      >
        <Cover id={first.id} v={first.cover_v} fill={first.cover_fill}>
          <span class="badges">
            <span class="kindtag">{"📀 " + tn("discs", g.discs.length)}</span>
            <span class="ribbon">{"✓ " + t("watched.dvd")}</span>
          </span>
          <span class="group-toggle" aria-hidden="true">
            <svg viewBox="0 0 24 24" width="22" height="22"><path fill="currentColor" d="M8.6 16.6 13.2 12 8.6 7.4 10 6l6 6-6 6z" /></svg>
          </span>
        </Cover>
        <span class="title">{g.name}</span>
        <span class="sub">
          {(first.year ? first.year + " · " : "") +
            (g.season === null ? tn("discs", g.discs.length) : t("season", { n: g.season })) +
            (seen && !watched ? " · " + t("group.seenOf", { seen, total: g.discs.length }) : "")}
        </span>
        {first.genres.length > 0 && <span class="genres">{discTags(aliases, first).slice(0, 3).join(" · ")}</span>}
        {resumed && (
          <span class="resume">{"▶ " + (rs && rs.disc !== null && rs.disc !== undefined ? t("group.continueDisc", { n: rs.disc }) : t("group.continue"))}</span>
        )}
      </button>
    </div>
  );
}
