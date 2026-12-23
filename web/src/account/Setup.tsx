// The first run: the interface's language, the administrator's account, the media folders found, TMDB, the DVD
// languages, and done. The account is made at the second step (POST /api/setup), which logs the browser in; the
// later steps change the settings as that administrator (PUT /api/settings).
import { useEffect, useState } from "preact/hooks";
import { api, errorText, json } from "../shared/api";
import { currentLang, setLang, t } from "../shared/i18n";
import type { Lang } from "../shared/i18n";
import { DiscLanguages, loadSettings, saveSettings, Suggestions, TmdbFields } from "./Settings";
import type { SettingsValues } from "./Settings";

interface Folder {
  path: string;
  dvd: number;
  bluray: number;
  cd: number;
}

const STEPS = 6;
const LANG_NAMES: [Lang, string][] = [["en", "English"], ["pt-BR", "Português (Brasil)"]];

export function Setup() {
  const [step, setStep] = useState(1);
  const [lang, setLangState] = useState<Lang>(currentLang());
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [folders, setFolders] = useState<Folder[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [values, setValues] = useState<SettingsValues | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const set = (change: Partial<SettingsValues>) => setValues((v) => (v ? { ...v, ...change } : v));

  useEffect(() => {
    api<{ needed: boolean; folders?: Folder[] }>("/api/setup").then((res) => {
      if (!res.needed) window.location.replace("/");
      else setFolders(res.folders || []);
    }, () => {});
  }, []);

  function chooseLang(l: Lang) {
    setLang(l, true); // the texts change at once, and the browser keeps it until the account says otherwise
    setLangState(l);
  }

  async function createAdmin(e: Event) {
    e.preventDefault();
    if (password !== confirm) {
      setError(t("acc.mismatch"));
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api("/api/setup", json("POST", { name: name.trim(), password, lang }));
      setStep(3);
      // What .env gave, with the interface's language where .env left the default.
      loadSettings().then((res) => {
        const s = res.settings;
        if (s.tmdb_language === "en-US" && lang !== "en") s.tmdb_language = lang;
        if (!s.dvd_menu_language && lang !== "en") s.dvd_menu_language = lang.split("-")[0];
        setValues(s);
      }, () => setLoadFailed(true));
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
    setBusy(false);
  }

  // Saves the settings of a step, then goes on.
  async function saveStep(e: Event, change: Partial<SettingsValues>, next: number) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await saveSettings(change);
      setStep(next);
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
    setBusy(false);
  }

  const found = folders.reduce((n, f) => n + f.dvd + f.bluray + f.cd, 0);

  return (
    <main class="acc-center">
      <img src="/static/logo.svg" alt="StreamISO" class="acc-logo" />
      <div class="panel acc-panel">
        <p class="muted small acc-step">{t("setup.step", { n: step, total: STEPS })}</p>

        {step === 1 && (
          <>
            <h2>{t("setup.title")}</h2>
            <p>{t("setup.lang.text")}</p>
            <div class="acc-choices" role="group" aria-label={t("setup.lang.title")}>
              {LANG_NAMES.map(([l, label]) => (
                <button key={l} type="button" lang={l} aria-pressed={lang === l ? "true" : "false"} onClick={() => chooseLang(l)}>{label}</button>
              ))}
            </div>
            <div class="actions">
              <div class="spacer" />
              <button type="button" class="primary" onClick={() => setStep(2)}>{t("next")}</button>
            </div>
          </>
        )}

        {step === 2 && (
          <form onSubmit={createAdmin}>
            <h2>{t("setup.admin.title")}</h2>
            <p>{t("setup.admin.text")}</p>
            <label>{t("acc.name")}
              <input id="setup-name" type="text" autocomplete="username" autofocus required maxLength={64} value={name}
                onInput={(e) => setName((e.target as HTMLInputElement).value)} />
            </label>
            <label>{t("acc.password")}
              <input id="setup-password" type="password" autocomplete="new-password" required minLength={4} value={password}
                onInput={(e) => setPassword((e.target as HTMLInputElement).value)} />
            </label>
            <label>{t("acc.confirm")}
              <input id="setup-confirm" type="password" autocomplete="new-password" required value={confirm}
                onInput={(e) => setConfirm((e.target as HTMLInputElement).value)} />
            </label>
            <p class="error" hidden={!error}>{error}</p>
            <div class="actions">
              <button type="button" onClick={() => setStep(1)}>{t("back")}</button>
              <div class="spacer" />
              <button type="submit" class="primary" disabled={busy}>{busy ? t("saving") : t("next")}</button>
            </div>
          </form>
        )}

        {step === 3 && (
          <>
            <h2>{t("setup.folders.title")}</h2>
            <p>{t("setup.folders.text")}</p>
            <ul class="acc-folders">
              {folders.map((f) => (
                <li key={f.path}>
                  <code>{f.path}</code>
                  <div class="muted small">{t("setup.folders.counts", { dvd: f.dvd, bluray: f.bluray, cd: f.cd })}</div>
                </li>
              ))}
            </ul>
            {found === 0 && <p class="muted small">{t("setup.folders.none")}</p>}
            <div class="actions">
              <div class="spacer" />
              <button type="button" class="primary" onClick={() => setStep(4)}>{t("next")}</button>
            </div>
          </>
        )}

        {step === 4 && values && (
          <form onSubmit={(e) => saveStep(e, { tmdb_key: values.tmdb_key, tmdb_language: values.tmdb_language }, 5)}>
            <h2>{t("set.metadata")}</h2>
            <p>{t("setup.meta.text")}</p>
            <Suggestions />
            <TmdbFields values={values} set={set} />
            <p class="error" hidden={!error}>{error}</p>
            <div class="actions">
              <button type="button" onClick={() => { setError(""); setStep(5); }}>{t("setup.skip")}</button>
              <div class="spacer" />
              <button type="submit" class="primary" disabled={busy}>{busy ? t("saving") : t("next")}</button>
            </div>
          </form>
        )}

        {step === 5 && values && (
          <form onSubmit={(e) => saveStep(e, {
            dvd_menu_language: values.dvd_menu_language, dvd_audio_language: values.dvd_audio_language,
            dvd_subtitle_language: values.dvd_subtitle_language,
          }, 6)}>
            <h2>{t("setup.dvd.title")}</h2>
            <p>{t("setup.dvd.text")}</p>
            <Suggestions />
            <DiscLanguages values={values} set={set} />
            <p class="error" hidden={!error}>{error}</p>
            <div class="actions">
              <button type="button" onClick={() => { setError(""); setStep(6); }}>{t("setup.skip")}</button>
              <div class="spacer" />
              <button type="submit" class="primary" disabled={busy}>{busy ? t("saving") : t("next")}</button>
            </div>
          </form>
        )}

        {(step === 4 || step === 5) && !values && (
          loadFailed ? (
            <>
              <p class="error">{t("set.loadFailed")}</p>
              <div class="actions">
                <div class="spacer" />
                <button type="button" class="primary" onClick={() => setStep(6)}>{t("setup.skip")}</button>
              </div>
            </>
          ) : <p class="muted">{t("loading")}</p>
        )}

        {step === 6 && (
          <>
            <h2>{t("setup.done.title")}</h2>
            <p>{t("setup.done.text")}</p>
            <div class="actions">
              <div class="spacer" />
              <button type="button" class="primary" onClick={() => window.location.replace("/")}>{t("setup.open")}</button>
            </div>
          </>
        )}
      </div>
    </main>
  );
}
