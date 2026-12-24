// The first run: the interface's language, the administrator's account, the media folders found, and done.
// The account is made at the second step (POST /api/setup), which logs the browser in.
import { useEffect, useState } from "preact/hooks";
import { api, errorText, json } from "../shared/api";
import { currentLang, setLang, t } from "../shared/i18n";
import type { Lang } from "../shared/i18n";

interface Folder {
  path: string;
  dvd: number;
  bluray: number;
  cd: number;
}

const STEPS = 4;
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

        {step === 4 && (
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
