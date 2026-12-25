// "Search as": what TMDB (a DVD) or MusicBrainz (a CD) finds for a name, to pick from. Nothing changes on the
// click of a result: the pick, or the only result, first asks whether to replace the disc's details with it.
import { useEffect, useRef, useState } from "preact/hooks";
import type { Disc, Match, MatchesAnswer } from "../shared/types";
import { api, errorText, json } from "../shared/api";
import { t } from "../shared/i18n";
import { Modal } from "./Modal";

interface Props {
  disc: Disc;
  query: string;
  /** After a match was applied: whether its cover came with it. */
  onApplied(cover: boolean): Promise<void>;
  onClose(): void;
}

function picture(m: Match, thumbUrl: string): string {
  return m.thumb || (m.poster_path ? thumbUrl + m.poster_path : "");
}

function caption(m: Match): string {
  return [m.artist, m.year, m.tmdb_kind === "tv" ? t("series") : ""].filter(Boolean).join(" · ");
}

export function MatchPicker({ disc: d, query, onApplied, onClose }: Props) {
  const [answer, setAnswer] = useState<MatchesAnswer | null>(null);
  const [error, setError] = useState("");
  const [chosen, setChosen] = useState<Match | null>(null);
  const [cover, setCover] = useState(true);
  const [busy, setBusy] = useState(false);
  const bodyRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let live = true;
    api<MatchesAnswer>("/api/disc/" + d.id + "/matches" + (query ? "?query=" + encodeURIComponent(query) : "")).then((res) => {
      if (!live) return;
      setAnswer(res);
      if (res.matches.length === 1) setChosen(res.matches[0]); // only one: straight to the question
    }, (err) => live && setError(errorText(err, t("mt.searchFailed"))));
    return () => {
      live = false;
    };
  }, []);

  // the first result, or the question's "Replace" button, takes the focus
  useEffect(() => {
    bodyRef.current?.querySelector<HTMLElement>(chosen ? "#mt-replace" : ".mt-item")?.focus();
  }, [answer, chosen]);

  // Escape goes back from the question to the list, or else closes; the editor behind waits.
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopImmediatePropagation();
      back();
    }
    document.addEventListener("keydown", onKey, true);
    return () => document.removeEventListener("keydown", onKey, true);
  }, [chosen, answer]);

  function back() {
    if (chosen && answer && answer.matches.length > 1) setChosen(null);
    else onClose();
  }

  async function replace() {
    if (!chosen) return;
    setBusy(true);
    setError("");
    try {
      const pick = d.kind === "cd" ? { mbid: chosen.mbid } : { tmdb_kind: chosen.tmdb_kind, tmdb_id: chosen.tmdb_id };
      const res = await api<{ cover: boolean }>("/api/disc/" + d.id + "/match", json("POST", { ...pick, cover }));
      await onApplied(res.cover);
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
      setBusy(false);
    }
  }

  const thumbUrl = answer ? answer.thumb_url : "";
  const cd = d.kind === "cd";
  return (
    <Modal id="matches" labelledBy="mt-heading" open={true} onClose={onClose}>
      <div class="panel picker-panel" ref={bodyRef}>
        <div class="season-head">
          <div class="spacer">
            <h2 id="mt-heading">{chosen ? t("mt.confirmHeading") : t("mt.heading", { query: answer ? answer.query : query || d.title })}</h2>
            {!chosen && answer && answer.matches.length > 1 && <p class="muted small">{t("mt.pick")}</p>}
          </div>
          <button type="button" id="mt-close" aria-label={t("close")} onClick={onClose}>✕</button>
        </div>

        {!answer && !error && <p class="muted">{t("searching")}</p>}
        {answer && !answer.matches.length && <p class="muted">{t(cd ? "mt.noneCd" : "mt.none")}</p>}

        {answer && !chosen && answer.matches.length > 0 && (
          <div class="mt-list">
            {answer.matches.map((m) => (
              <button key={(m.mbid || m.tmdb_kind + ":" + m.tmdb_id)} type="button" class={"mt-item" + (cd ? " cd" : "")} onClick={() => setChosen(m)}>
                <span class="mt-pic">{picture(m, thumbUrl) && <img alt="" loading="lazy" src={picture(m, thumbUrl)} />}</span>
                <span class="mt-text">
                  <span class="mt-title">{m.title}</span>
                  <span class="muted small">{caption(m)}</span>
                  {m.overview && <span class="mt-overview muted small">{m.overview}</span>}
                </span>
              </button>
            ))}
          </div>
        )}

        {chosen && (
          <div class="mt-confirm">
            <p>{t("mt.confirm")}</p>
            <div class="mt-compare">
              <figure class={cd ? "cd" : ""}>
                <figcaption class="muted small">{t("mt.now")}</figcaption>
                <img alt="" src={"/api/cover/" + d.id + "?v=" + d.cover_v} />
                <b>{d.title}</b>
                <span class="muted small">{[d.artist, d.year].filter(Boolean).join(" · ")}</span>
              </figure>
              <span class="mt-arrow" aria-hidden="true">→</span>
              <figure class={cd ? "cd" : ""}>
                <figcaption class="muted small">{t("mt.new")}</figcaption>
                {picture(chosen, thumbUrl) ? <img alt="" src={picture(chosen, thumbUrl)} /> : <span class="mt-nopic" />}
                <b>{chosen.title}</b>
                <span class="muted small">{caption(chosen)}</span>
              </figure>
            </div>
            {chosen.overview && <p class="muted small mt-overview-full">{chosen.overview}</p>}
            <p class="muted small">{t("mt.what")}</p>
            <label class="check"><input id="mt-cover" type="checkbox" checked={cover} onChange={(e) => setCover((e.target as HTMLInputElement).checked)} /> {t("mt.cover")}</label>
          </div>
        )}

        <p class="error" hidden={!error}>{error}</p>
        {chosen && (
          <div class="actions">
            <div class="spacer" />
            <button type="button" id="mt-back" onClick={back}>{answer && answer.matches.length > 1 ? t("mt.back") : t("cancel")}</button>
            <button type="button" id="mt-replace" class="primary" disabled={busy} onClick={replace}>{busy ? t("mt.replacing") : t("mt.replace")}</button>
          </div>
        )}
      </div>
    </Modal>
  );
}
