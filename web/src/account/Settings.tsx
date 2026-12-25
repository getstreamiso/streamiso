// The settings screen (administrators only): the libraries, metadata, video quality, DVDs, the server's names
// and the login with Jellyfin accounts. This screen decides them (GET and PUT
// /api/settings).
import { useEffect, useState } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { api, errorText, json } from "../shared/api";
import { t } from "../shared/i18n";
import { SaveButton, useSave } from "../shared/SaveButton";
import { LibraryEditor } from "./Libraries";
import { ThumbsProgress } from "./ThumbsProgress";
import type { Library } from "./Libraries";

export interface SettingsValues {
  tmdb_key: string;
  tmdb_language: string;
  musicbrainz_contact: string;
  stream_resolution: string;
  bluray_resolution: string;
  stream_fps: number;
  stream_bitrate: number;
  bluray_bitrate: number;
  encoder_threads: number;
  stream_keyint: number;
  h264_profile: string;
  deinterlace: string;
  dvd_menu_language: string;
  dvd_audio_language: string;
  dvd_subtitle_language: string;
  server_name: string;
  allowed_hosts: string[];
  player_url: string;
  jellyfin_url: string;
  jellyfin_login: boolean;
  jellyfin_admins: boolean;
  libraries: Library[];
}

interface SettingsAnswer {
  settings: SettingsValues;
  choices: { h264_profile: string[]; deinterlace: string[]; library_kind: string[] };
}

export const loadSettings = () => api<SettingsAnswer>("/api/settings");

export const saveSettings = (change: Partial<SettingsValues>) =>
  api<SettingsAnswer>("/api/settings", json("PUT", change));

const TMDB_LANGUAGES = ["en-US", "en-GB", "pt-BR", "pt-PT", "es-ES", "es-MX", "fr-FR", "de-DE", "it-IT", "ja-JP"];
const DISC_LANGUAGES = ["pt", "en", "es", "fr", "de", "it", "ja"];
const RESOLUTIONS = ["640x360", "854x480", "1024x576", "1280x720", "1920x1080"];

function text(e: Event): string {
  return (e.target as HTMLInputElement).value;
}

/** A field with its label and what it does. */
export function Field({ id, help, children }: { id: string; help?: string; children: ComponentChildren }) {
  return (
    <div class="set-field">
      <label for={"set-" + id}>{t(("field." + id) as "field.tmdb_key")}</label>
      {children}
      {help && <p class="muted small">{help}</p>}
    </div>
  );
}

/** The lists the text fields suggest from. */
export function Suggestions() {
  return (
    <>
      <datalist id="tmdb-languages">{TMDB_LANGUAGES.map((l) => <option key={l} value={l} />)}</datalist>
      <datalist id="disc-languages">{DISC_LANGUAGES.map((l) => <option key={l} value={l} />)}</datalist>
      <datalist id="resolutions">{RESOLUTIONS.map((r) => <option key={r} value={r} />)}</datalist>
    </>
  );
}

/** The three DVD language fields (also a step of the setup). */
export function DiscLanguages({ values, set }: { values: SettingsValues; set(change: Partial<SettingsValues>): void }) {
  const one = (id: "dvd_menu_language" | "dvd_audio_language" | "dvd_subtitle_language") => (
    <Field id={id}>
      <input id={"set-" + id} type="text" list="disc-languages" maxLength={3} placeholder={t("set.discDecides")}
        value={values[id]} onInput={(e) => set({ [id]: text(e).trim().toLowerCase() })} />
    </Field>
  );
  return (
    <>
      {one("dvd_menu_language")}
      {one("dvd_audio_language")}
      {one("dvd_subtitle_language")}
      <p class="muted small">{t("set.discLanguagesHelp")}</p>
    </>
  );
}

/** The TMDB fields (also a step of the setup). */
export function TmdbFields({ values, set }: { values: SettingsValues; set(change: Partial<SettingsValues>): void }) {
  return (
    <>
      <Field id="tmdb_key" help={t("set.tmdbKeyHelp")}>
        <input id="set-tmdb_key" type="password" autocomplete="off" spellcheck={false} value={values.tmdb_key}
          onInput={(e) => set({ tmdb_key: text(e).trim() })} />
      </Field>
      <Field id="tmdb_language" help={t("set.tmdbLanguageHelp")}>
        <input id="set-tmdb_language" type="text" list="tmdb-languages" required maxLength={5} value={values.tmdb_language}
          onInput={(e) => set({ tmdb_language: text(e).trim() })} />
      </Field>
    </>
  );
}

/** The Jellyfin server whose users may log in, with a button that checks the address. */
function JellyfinFields({ values, set }: { values: SettingsValues; set(change: Partial<SettingsValues>): void }) {
  const [test, setTest] = useState({ text: "", error: false });

  async function check() {
    setTest({ text: t("set.jellyfinTesting"), error: false });
    try {
      const res = await api<{ name: string; version: string }>("/api/settings/jellyfin/test", json("POST", { url: values.jellyfin_url }));
      setTest({ text: t("set.jellyfinFound", { name: res.name, version: res.version }), error: false });
    } catch (err) {
      setTest({ text: errorText(err, t("set.jellyfinNotFound")), error: true });
    }
  }

  return (
    <>
      <p class="muted small">{t("set.jellyfinIntro")}</p>
      <Field id="jellyfin_url" help={t("set.jellyfinUrlHelp")}>
        <div class="set-inline">
          <input id="set-jellyfin_url" type="url" spellcheck={false} placeholder="http://192.168.0.10:8096" value={values.jellyfin_url}
            onInput={(e) => { set({ jellyfin_url: text(e).trim() }); setTest({ text: "", error: false }); }} />
          <button type="button" disabled={!values.jellyfin_url} onClick={check}>{t("set.jellyfinTest")}</button>
        </div>
      </Field>
      <p class={test.error ? "error" : "acc-ok"} hidden={!test.text}>{test.text}</p>
      <label class="check"><input type="checkbox" checked={values.jellyfin_login}
        onChange={(e) => set({ jellyfin_login: (e.target as HTMLInputElement).checked })} /> {t("field.jellyfin_login")}</label>
      <label class="check" hidden={!values.jellyfin_login}><input type="checkbox" checked={values.jellyfin_admins}
        onChange={(e) => set({ jellyfin_admins: (e.target as HTMLInputElement).checked })} /> {t("field.jellyfin_admins")}</label>
    </>
  );
}

/** The parts of the settings, a section of the account page each. */
export const SETTINGS_SECTIONS = ["libraries", "metadata", "video", "dvd", "access", "jellyfin"] as const;
export type SettingsSection = (typeof SETTINGS_SECTIONS)[number];

export const SECTION_TITLE: Record<SettingsSection, "set.libraries" | "set.metadata" | "set.video" | "set.dvd" | "set.access" | "set.jellyfin"> = {
  libraries: "set.libraries", metadata: "set.metadata", video: "set.video", dvd: "set.dvd", access: "set.access", jellyfin: "set.jellyfin",
};

/** The settings: one form, of which only the section chosen shows. It stays on the page while another section
 * shows, so what was changed and not yet saved stays, and Save saves every section. */
export function Settings({ section, onSection }: { section: SettingsSection; onSection(s: SettingsSection): void }) {
  const [answer, setAnswer] = useState<SettingsAnswer | null>(null);
  const [values, setValues] = useState<SettingsValues | null>(null);
  const [hosts, setHosts] = useState("");
  const [note, setNote] = useState({ text: "", error: false });
  const saving = useSave();

  function show(a: SettingsAnswer) {
    setAnswer(a);
    setValues(a.settings);
    setHosts(a.settings.allowed_hosts.join("\n"));
  }

  useEffect(() => {
    loadSettings().then(show, (err) => setNote({ text: errorText(err, t("set.loadFailed")), error: true }));
  }, []);

  if (!values || !answer) {
    return (
      <section class="panel" id="settings">
        <h3>{t(SECTION_TITLE[section])}</h3>
        <p class={note.error ? "error" : "muted"}>{note.text || t("loading")}</p>
      </section>
    );
  }

  const set = (change: Partial<SettingsValues>) => setValues({ ...values, ...change });
  const number = (id: "stream_fps" | "stream_bitrate" | "bluray_bitrate" | "encoder_threads" | "stream_keyint",
    min: number, max: number, step = 1) => (
    <input id={"set-" + id} type="number" required min={min} max={max} step={step} value={values[id]}
      onInput={(e) => set({ [id]: Number(text(e)) })} />
  );

  async function save(e: Event) {
    e.preventDefault();
    // A field left invalid in another section: to it (the browser would not say why nothing happens).
    const bad = (e.currentTarget as HTMLFormElement).querySelector<HTMLInputElement>(":invalid");
    if (bad) {
      const where = (bad.closest("[data-section]") as HTMLElement | null)?.dataset.section as SettingsSection | undefined;
      if (where && where !== section) onSection(where);
      setTimeout(() => bad.reportValidity(), 0);
      return;
    }
    setNote({ text: "", error: false });
    const change = { ...values!, allowed_hosts: hosts.split(/[\s,]+/).filter(Boolean) };
    await saving.run(() => saveSettings(change).then(show, (err) => {
      setNote({ text: errorText(err, t("ed.saveFailed")), error: true }); // why: the field to fix
      throw err;
    }));
  }

  return (
    <form class="panel" id="settings" onSubmit={save} autocomplete="off" noValidate>
      <h3>{t(SECTION_TITLE[section])}</h3>
      <Suggestions />

      <div data-section="libraries" hidden={section !== "libraries"}>
      <p class="muted small">{t("set.librariesIntro")}</p>
      <LibraryEditor libraries={values.libraries} kinds={answer.choices.library_kind}
        onChange={(libraries) => set({ libraries })} />
      <h4>{t("thumbs.title")}</h4>
      <ThumbsProgress />
      </div>

      <div data-section="metadata" hidden={section !== "metadata"}>
      <TmdbFields values={values} set={set} />
      <Field id="musicbrainz_contact" help={t("set.contactHelp")}>
        <input id="set-musicbrainz_contact" type="text" maxLength={200} value={values.musicbrainz_contact}
          onInput={(e) => set({ musicbrainz_contact: text(e) })} />
      </Field>
      </div>

      <div data-section="video" hidden={section !== "video"}>
      <p class="muted small">{t("set.videoIntro")} {t("set.nextDisc")}</p>
      <div class="set-grid">
        <Field id="stream_resolution" help={t("set.resolutionHelp")}>
          <input id="set-stream_resolution" type="text" list="resolutions" required value={values.stream_resolution}
            onInput={(e) => set({ stream_resolution: text(e).trim() })} />
        </Field>
        <Field id="bluray_resolution" help={t("set.blurayResolutionHelp")}>
          <input id="set-bluray_resolution" type="text" list="resolutions" placeholder={t("set.sameAsDvd")}
            value={values.bluray_resolution} onInput={(e) => set({ bluray_resolution: text(e).trim() })} />
        </Field>
        <Field id="stream_fps" help={t("set.fpsHelp")}>{number("stream_fps", 10, 60)}</Field>
        <Field id="encoder_threads" help={t("set.threadsHelp")}>{number("encoder_threads", 1, 64)}</Field>
        <Field id="stream_bitrate" help={t("set.bitrateHelp")}>{number("stream_bitrate", 300, 100000, 100)}</Field>
        <Field id="bluray_bitrate" help={t("set.blurayBitrateHelp")}>{number("bluray_bitrate", 300, 100000, 100)}</Field>
        <Field id="h264_profile" help={t("set.profileHelp")}>
          <select id="set-h264_profile" value={values.h264_profile} onChange={(e) => set({ h264_profile: text(e) })}>
            {answer.choices.h264_profile.map((p) => <option key={p} value={p}>{t(("profile." + p) as "profile.baseline")}</option>)}
          </select>
        </Field>
        <Field id="stream_keyint" help={t("set.keyintHelp")}>{number("stream_keyint", 0, 600)}</Field>
      </div>
      </div>

      <div data-section="dvd" hidden={section !== "dvd"}>
      <p class="muted small">{t("set.nextDisc")}</p>
      <Field id="deinterlace" help={t("set.deinterlaceHelp")}>
        <select id="set-deinterlace" value={values.deinterlace} onChange={(e) => set({ deinterlace: text(e) })}>
          {answer.choices.deinterlace.map((m) => <option key={m} value={m}>{t(("deint." + m) as "deint.yadif")}</option>)}
        </select>
      </Field>
      <div class="set-grid set-grid-3">
        <DiscLanguages values={values} set={set} />
      </div>
      </div>

      <div data-section="access" hidden={section !== "access"}>
      <Field id="server_name" help={t("set.serverNameHelp")}>
        <input id="set-server_name" type="text" maxLength={60} placeholder="StreamISO" value={values.server_name}
          onInput={(e) => set({ server_name: text(e) })} />
      </Field>
      <Field id="allowed_hosts" help={t("set.hostsHelp")}>
        <textarea id="set-allowed_hosts" rows={3} spellcheck={false} placeholder="streamiso.example.com" value={hosts}
          onInput={(e) => setHosts(text(e))} />
      </Field>
      <Field id="player_url" help={t("set.playerUrlHelp")}>
        <input id="set-player_url" type="url" spellcheck={false} placeholder="https://player.example.com" value={values.player_url}
          onInput={(e) => set({ player_url: text(e).trim() })} />
      </Field>
      </div>

      <div data-section="jellyfin" hidden={section !== "jellyfin"}>
      <JellyfinFields values={values} set={set} />
      </div>

      <p class={note.error ? "error" : "acc-ok"} hidden={!note.text}>{note.text}</p>
      <div class="actions">
        <div class="spacer" />
        <SaveButton state={saving.state} />
      </div>
    </form>
  );
}
