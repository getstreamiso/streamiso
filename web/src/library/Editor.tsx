// The editor of one disc: its details, cover and genres, a new online search, and the poster picker.
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Disc } from "../shared/types";
import { api, errorText, json } from "../shared/api";
import { formatSize } from "../shared/format";
import { t } from "../shared/i18n";
import { Icon } from "../shared/icons";
import { cmpText, DEFAULT_GENRES, genreTag, groupSiblings, seasonOf, seenLabel } from "./catalog";
import { MatchPicker } from "./MatchPicker";
import { Modal } from "./Modal";
import { PosterPicker } from "./PosterPicker";

interface Props {
  disc: Disc; // kept fresh by the library after each reload
  all: Disc[];
  knownGenres: string[];
  aliases: Record<string, string>;
  tmdbOn: boolean;
  /** CDs can be searched for: a contact for MusicBrainz is set. */
  musicbrainzOn: boolean;
  /** The user can change the settings: the reason "Search as" is off links to them. */
  admin: boolean;
  reload(): Promise<void>;
  /** Closes the editor; saved tells the library to reload and focus the disc's card. */
  onClose(saved: boolean): void;
  onPicker(open: boolean): void;
}

function valueOf(v: number | string | null | undefined): string {
  return v !== undefined && v !== null ? String(v) : "";
}

/** A field edited by hand is locked: the automatic updates leave it as it is. Its lock unlocks it, which empties
 * it, so what was found shows (in grey) and is used. */
function Lock({ on, onUnlock }: { on: boolean; onUnlock(): void }) {
  if (!on) return null;
  return (
    <button type="button" class="lock" title={t("ed.locked")} aria-label={t("ed.unlock")} onClick={(e) => { e.preventDefault(); onUnlock(); }}>
      <Icon name="lock" size={14} />
    </button>
  );
}

function numOrNull(v: string): number | null {
  const t = v.trim();
  return t === "" ? null : Number(t);
}

export function Editor({ disc: d, all, knownGenres, aliases, tmdbOn, musicbrainzOn, admin, reload, onClose, onPicker }: Props) {
  const c = d.custom || {};
  const a = d.auto || ({} as Disc["auto"]);
  const [title, setTitle] = useState(c.title || "");
  const [sortTitle, setSortTitle] = useState(c.sort_title || "");
  const [year, setYear] = useState(valueOf(c.year));
  const [season, setSeason] = useState(valueOf(c.season));
  const [discNo, setDiscNo] = useState(valueOf(c.disc));
  const [genres, setGenres] = useState((c.genres || []).join(", "));
  const [synopsis, setSynopsis] = useState(c.synopsis || "");
  const [watched, setWatched] = useState(!!d.watched);
  const [fill, setFill] = useState(!!d.cover_fill);
  const [pendingFile, setPendingFile] = useState<File | null>(null);
  const [removeCover, setRemoveCover] = useState(false);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [query, setQuery] = useState("");
  const [lookupNote, setLookupNote] = useState("");
  const [matching, setMatching] = useState(false);
  const [picker, setPicker] = useState(false);
  const titleRef = useRef<HTMLInputElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const postersRef = useRef<HTMLButtonElement>(null);
  const lookupRef = useRef<HTMLButtonElement>(null);

  useEffect(() => titleRef.current?.focus(), []);
  useEffect(() => onPicker(picker || matching), [picker, matching]);

  // Escape closes the poster picker, or else the editor (the search results handle their own).
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key !== "Escape" || matching) return;
      e.preventDefault();
      if (picker) closePicker();
      else onClose(false);
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [picker, matching]);

  const pendingUrl = useMemo(() => (pendingFile ? URL.createObjectURL(pendingFile) : ""), [pendingFile]);

  const genreList = () => genres.split(",").map((s) => s.trim()).filter(Boolean);

  // The chips are named by their tag, so one is on for the same genre typed in English ("Comedy" for "Comédia").
  const chips = useMemo(() => {
    const seen: Record<string, boolean> = {};
    const names: string[] = [];
    for (const g of DEFAULT_GENRES.map((x) => genreTag(aliases, x)).concat(knownGenres)) {
      const k = g.toLowerCase();
      if (!seen[k]) {
        seen[k] = true;
        names.push(g);
      }
    }
    return names.sort(cmpText);
  }, [aliases, knownGenres]);
  const chosen = genreList().map((g) => genreTag(aliases, g).toLowerCase());

  function toggleChip(g: string) {
    const list = genreList();
    let idx = -1;
    list.forEach((x, i) => {
      if (genreTag(aliases, x).toLowerCase() === g.toLowerCase()) idx = i;
    });
    if (idx === -1) list.push(g);
    else list.splice(idx, 1);
    setGenres(list.join(", "));
  }

  function closePicker() {
    setPicker(false);
    setTimeout(() => postersRef.current?.focus(), 0);
  }

  async function applyCoverChange() {
    if (pendingFile) {
      const fd = new FormData();
      fd.append("cover", pendingFile);
      await api("/api/disc/" + d.id + "/cover", { method: "POST", body: fd });
    } else if (removeCover) {
      await api("/api/disc/" + d.id + "/cover", { method: "DELETE" });
    }
  }

  async function save(e: Event) {
    e.preventDefault();
    setSaving(true);
    setError("");
    try {
      await api("/api/disc/" + d.id + "/meta", json("PUT", {
        title, sort_title: sortTitle, year: numOrNull(year), season: numOrNull(season), disc: numOrNull(discNo),
        genres: genreList(), synopsis, watched, cover_fill: fill,
      }));
      await applyCoverChange();
      onClose(true);
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
      setSaving(false);
    }
  }

  async function reset() {
    if (!window.confirm(t("ed.confirmClear"))) return;
    try {
      await api("/api/disc/" + d.id + "/meta", json("PUT", {}));
      await api("/api/disc/" + d.id + "/cover", { method: "DELETE" });
      onClose(true);
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
  }

  function closeMatches() {
    setMatching(false);
    setTimeout(() => lookupRef.current?.focus(), 0);
  }

  // A match replaced the details: the edits of these fields are gone, and the form shows what was found.
  async function matched(cover: boolean) {
    await reload();
    setTitle("");
    setYear("");
    setGenres("");
    setSynopsis("");
    setPendingFile(null);
    setRemoveCover(false);
    setLookupNote(t(cover ? "ed.matched" : "ed.matchedNoCover"));
    closeMatches();
  }

  // "Search as" needs TMDB's key (DVDs) or a contact for MusicBrainz (CDs): without it, why and where to set it
  const searchOff = d.kind === "cd" ? (musicbrainzOn ? "" : "ed.needContact") : (tmdbOn ? "" : "ed.needTmdb");

  const coverUrl = "/api/cover/" + d.id + "?v=" + d.cover_v;
  const coverNote = pendingFile ? t("ed.coverPending") : removeCover ? t("ed.coverRemoving") : "";
  const siblings = groupSiblings(all, d);
  const s = seasonOf(d);

  return (
    <>
      <Modal id="editor" labelledBy="ed-heading" open={true} onClose={() => onClose(false)}>
        <form id="ed-form" class="panel" autocomplete="off" onSubmit={save}>
          <h2 id="ed-heading">{t("ed.heading", { title: d.title })}</h2>
          <p id="ed-info" class="muted small">{d.rel + (d.label ? " · " + t("ed.label", { label: d.label }) : "") + " · " + formatSize(d.size)}</p>

          <div class="ed-grid">
            <div class={"ed-cover" + (d.kind === "cd" ? " cd" : "")}>
              <img id="ed-cover" alt={t("ed.currentCover")} class={(fill ? "fill" : "") + (removeCover && !pendingFile ? " faded" : "")} src={pendingUrl || coverUrl} />
              <label class="check fill-check"><input id="ed-fill" type="checkbox" checked={fill} onChange={(e) => setFill((e.target as HTMLInputElement).checked)} /> {t("ed.fill")}</label>
              <label class="btn" for="ed-cover-file">{t("ed.changeCover")}</label>
              <input
                id="ed-cover-file"
                ref={fileRef}
                type="file"
                accept="image/jpeg,image/png,image/webp"
                hidden
                onChange={(e) => {
                  const f = (e.target as HTMLInputElement).files?.[0];
                  if (!f) return;
                  setPendingFile(f);
                  setRemoveCover(false);
                }}
              />
              <button type="button" id="ed-posters" ref={postersRef} hidden={d.kind === "cd" || !tmdbOn} onClick={() => setPicker(true)}>{t("ed.onlinePoster")}</button>
              <button
                type="button"
                id="ed-cover-remove"
                hidden={!((d.custom_cover && !removeCover) || pendingFile)}
                onClick={() => {
                  if (pendingFile) {
                    setPendingFile(null);
                    if (fileRef.current) fileRef.current.value = "";
                  } else if (d.custom_cover) setRemoveCover(true);
                }}
              >{t("ed.removeCover")}</button>
              <p id="ed-cover-note" class="muted small" hidden={!coverNote}>{coverNote}</p>
            </div>

            <div class="ed-fields">
              <label>{t("ed.title")} <Lock on={title.trim() !== ""} onUnlock={() => setTitle("")} />
                <input id="ed-title" ref={titleRef} type="text" maxLength={200} value={title} placeholder={a.title || ""} onInput={(e) => setTitle((e.target as HTMLInputElement).value)} />
              </label>
              <label>{t("ed.sortAs")} <span class="muted small">{t("ed.sortHint")}</span>
                {/* an empty sort title sorts by the title: show which one */}
                <input id="ed-sort" type="text" maxLength={200} value={sortTitle} placeholder={title.trim() || a.title || ""} onInput={(e) => setSortTitle((e.target as HTMLInputElement).value)} />
              </label>
              <div class="row">
                <label>{t("ed.year")} <Lock on={year !== ""} onUnlock={() => setYear("")} />
                  <input id="ed-year" type="number" min="1888" max="2100" value={year} placeholder={valueOf(a.year)} onInput={(e) => setYear((e.target as HTMLInputElement).value)} />
                </label>
                <label>{t("ed.season")} <Lock on={season !== ""} onUnlock={() => setSeason("")} />
                  <input id="ed-season" type="number" min="0" max="999" value={season} placeholder={valueOf(a.season)} onInput={(e) => setSeason((e.target as HTMLInputElement).value)} />
                </label>
                <label>{t("ed.disc")} <Lock on={discNo !== ""} onUnlock={() => setDiscNo("")} />
                  <input id="ed-disc" type="number" min="1" max="999" value={discNo} placeholder={valueOf(a.disc)} onInput={(e) => setDiscNo((e.target as HTMLInputElement).value)} />
                </label>
              </div>
              <label>{t("ed.genres")} <Lock on={genres.trim() !== ""} onUnlock={() => setGenres("")} /> <span class="muted small">{t("ed.genresHint")}</span>
                <input id="ed-genres" type="text" value={genres} placeholder={(a.genres || []).join(", ")} onInput={(e) => setGenres((e.target as HTMLInputElement).value)} />
              </label>
              <div id="ed-chips" class="chips">
                {chips.map((g) => (
                  <button key={g} type="button" class="chip" aria-pressed={chosen.indexOf(g.toLowerCase()) !== -1 ? "true" : "false"} onClick={() => toggleChip(g)}>{g}</button>
                ))}
              </div>
              <label>{t("ed.synopsis")} <Lock on={synopsis.trim() !== ""} onUnlock={() => setSynopsis("")} />
                <textarea id="ed-synopsis" rows={5} maxLength={4000} value={synopsis} placeholder={a.synopsis || ""} onInput={(e) => setSynopsis((e.target as HTMLTextAreaElement).value)} />
              </label>
              <label class="check"><input id="ed-watched" type="checkbox" checked={watched} onChange={(e) => setWatched((e.target as HTMLInputElement).checked)} /> <span id="ed-watched-label">{seenLabel(d)}</span></label>
              <div class="lookup">
                <label class="grow">{t("ed.searchAs")}
                  <input
                    id="ed-query"
                    type="text"
                    maxLength={200}
                    placeholder={t("ed.queryPlaceholder")}
                    value={query}
                    onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
                    disabled={!!searchOff}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") { // searches, rather than saving the form
                        e.preventDefault();
                        if (!searchOff) setMatching(true);
                      }
                    }}
                  />
                </label>
                <button type="button" id="ed-lookup" ref={lookupRef} disabled={matching || !!searchOff} onClick={() => setMatching(true)}>{t("ed.search")}</button>
              </div>
              {searchOff && (
                <p id="ed-lookup-off" class="error small">
                  {t(searchOff as "ed.needTmdb")}{" "}
                  {admin
                    ? <a href="/account#metadata">{t("ed.openSettings")}</a>
                    : t("ed.askAdmin")}
                </p>
              )}
              <p id="ed-lookup-note" class="muted small" hidden={!lookupNote}>{lookupNote}</p>
            </div>
          </div>

          <p id="ed-error" class="error" hidden={!error}>{error}</p>
          <div class="actions">
            <button type="button" id="ed-reset" class="danger" onClick={reset}>{t("ed.clear")}</button>
            <div class="spacer" />
            <button type="button" id="ed-cancel" onClick={() => onClose(false)}>{t("cancel")}</button>
            <button type="submit" id="ed-save" class="primary" disabled={saving}>{t("save")}</button>
          </div>
        </form>
      </Modal>
      {matching && (
        <MatchPicker disc={d} query={query.trim()} onApplied={matched} onClose={closeMatches} />
      )}
      {picker && (
        <PosterPicker
          disc={d}
          siblings={siblings}
          groupWord={s && s.season === null ? "film" : "season"}
          initialQuery={query.trim()}
          reload={reload}
          onSaved={(covered) => setLookupNote(t(covered ? "ed.posterCovered" : "ed.posterSaved"))}
          onClose={closePicker}
        />
      )}
    </>
  );
}
