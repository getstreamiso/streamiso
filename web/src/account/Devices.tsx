// The devices logged in to the account (browsers and apps), which can be logged out from here; for an
// administrator, everyone's, and the API keys for scripts.
import { useEffect, useRef, useState } from "preact/hooks";
import { api, errorText, json } from "../shared/api";
import { currentLang, t } from "../shared/i18n";

export interface Device {
  id: number;
  kind: "web" | "app" | "key";
  name: string;
  agent: string;
  addr: string;
  created: number;
  seen: number;
  current: boolean;
  user?: { id: number; name: string };
}

/** A browser's name and system, from its User-Agent ("Firefox on Windows"); "" when it says nothing known. */
export function describeAgent(agent: string): string {
  const browsers: [RegExp, string][] = [
    [/Edg\//, "Edge"], [/OPR\/|Opera/, "Opera"], [/SamsungBrowser/, "Samsung Internet"], [/Firefox\//, "Firefox"],
    [/Chrome\//, "Chrome"], [/Safari\//, "Safari"],
  ];
  const systems: [RegExp, string][] = [
    [/Tizen/, "Tizen"], [/Web0S|webOS/, "webOS"], [/Android/, "Android"], [/iPhone|iPad/, "iOS"],
    [/Windows/, "Windows"], [/Mac OS X|Macintosh/, "macOS"], [/CrOS/, "ChromeOS"], [/Linux/, "Linux"],
  ];
  const browser = browsers.find(([re]) => re.test(agent));
  const system = systems.find(([re]) => re.test(agent));
  if (browser && system) return t("dev.on", { browser: browser[1], system: system[1] });
  return browser ? browser[1] : system ? system[1] : "";
}

/** "5 minutes ago", in the page's language. */
function ago(unix: number): string {
  const s = Math.round(unix - Date.now() / 1000);
  const rtf = new Intl.RelativeTimeFormat(currentLang(), { numeric: "auto" });
  const steps: [number, Intl.RelativeTimeFormatUnit][] = [[60, "second"], [3600, "minute"], [86400, "hour"], [86400 * 30, "day"], [86400 * 365, "month"]];
  if (Math.abs(s) < 60) return rtf.format(0, "minute");
  for (let i = 1; i < steps.length; i++) {
    if (Math.abs(s) < steps[i][0]) return rtf.format(Math.round(s / steps[i - 1][0]), steps[i][1]);
  }
  return rtf.format(Math.round(s / (86400 * 365)), "year");
}

function deviceName(d: Device): string {
  return d.name || describeAgent(d.agent) || (d.kind === "app" ? t("dev.anApp") : t("dev.aBrowser"));
}

function DeviceRow({ d, everyone, onRevoke }: { d: Device; everyone: boolean; onRevoke(d: Device): void }) {
  const details = [t(d.kind === "app" ? "dev.kindApp" : "dev.kindWeb"), t("dev.seen", { when: ago(d.seen) })];
  if (d.addr) details.push(d.addr);
  return (
    <li>
      <span class="avatar" aria-hidden="true">{d.kind === "app" ? "▣" : "◍"}</span>
      <span class="dev-text">
        <span>{deviceName(d)}{everyone && d.user ? " · " + d.user.name : ""}</span>
        <span class="muted small">{details.join(" · ")}</span>
      </span>
      {d.current && <span class="tag">{t("dev.this")}</span>}
      <div class="spacer" />
      {!d.current && <button type="button" onClick={() => onRevoke(d)}>{t("dev.logOut")}</button>}
    </li>
  );
}

/** The code a device shows for Quick Connect, without spaces or dashes ("123 456" gives "123456"). */
export function cleanCode(text: string): string {
  return text.replace(/\D/g, "").slice(0, 6);
}

/**
 * Quick Connect: a TV shows a code, and typing it here logs the TV in to this account. A link may bring the code
 * along (/account?code=123456).
 */
export function QuickConnect({ onDone, focus }: { onDone(): void; focus?: boolean }) {
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (focus) input.current?.focus();
  }, []);
  const [code, setCode] = useState(() => cleanCode(new URLSearchParams(window.location.search).get("code") ?? ""));
  const [done, setDone] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function authorize(e: Event) {
    e.preventDefault();
    setBusy(true);
    try {
      const res = await api<{ device: string }>("/api/quickconnect/authorize", json("POST", { code }));
      setDone(res.device);
      setCode("");
      setError("");
      onDone();
    } catch (err) {
      setDone("");
      setError(errorText(err, t("ed.saveFailed")));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section class="panel" id="quickconnect">
      <h3>{t("qc.title")}</h3>
      <p class="muted small">{t("qc.text")}</p>
      <form class="qc-form" onSubmit={authorize}>
        <label>{t("qc.code")}
          <input ref={input} type="text" inputMode="numeric" autoComplete="one-time-code" required pattern="\d{6}" maxLength={7}
            value={code} onInput={(e) => setCode(cleanCode((e.target as HTMLInputElement).value))} />
        </label>
        <button type="submit" class="primary" disabled={busy || code.length !== 6}>{t("qc.authorize")}</button>
      </form>
      {done && <p class="qc-done">{t("qc.done", { name: done })}</p>}
      <p class="error" hidden={!error}>{error}</p>
    </section>
  );
}

/** The logged-in devices: one's own, or everyone's for an administrator. A new version reloads the list. */
export function Devices({ everyone, version = 0 }: { everyone: boolean; version?: number }) {
  const [list, setList] = useState<Device[] | null>(null);
  const [error, setError] = useState("");
  const base = everyone ? "/api/devices" : "/api/me/devices";

  const load = () => api<{ devices: Device[] }>(base).then((res) => setList(res.devices), (err) => setError(errorText(err, t("dev.loadFailed"))));
  useEffect(() => {
    load();
  }, [base, version]);

  async function revoke(d: Device) {
    if (!window.confirm(t("dev.confirm", { name: deviceName(d) }))) return;
    try {
      await api(base + "/" + d.id, { method: "DELETE" });
      setError("");
      load();
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
  }

  return (
    <section class="panel" id="devices">
      <h3>{everyone ? t("dev.everyone") : t("dev.title")}</h3>
      <p class="muted small">{t("dev.text")}</p>
      {list === null && !error && <p class="muted">{t("loading")}</p>}
      {list && (
        <ul class="acc-users dev-list">
          {list.map((d) => <DeviceRow key={d.id} d={d} everyone={everyone} onRevoke={revoke} />)}
        </ul>
      )}
      <p class="error" hidden={!error}>{error}</p>
    </section>
  );
}

/** The administrator's API keys, for scripts and integrations. */
export function ApiKeys() {
  const [list, setList] = useState<Device[] | null>(null);
  const [name, setName] = useState("");
  const [made, setMade] = useState<{ name: string; token: string } | null>(null);
  const [error, setError] = useState("");

  const load = () => api<{ keys: Device[] }>("/api/keys").then((res) => setList(res.keys), (err) => setError(errorText(err, t("dev.loadFailed"))));
  useEffect(() => {
    load();
  }, []);

  async function create(e: Event) {
    e.preventDefault();
    try {
      const res = await api<{ key: Device; token: string }>("/api/keys", json("POST", { name: name.trim() }));
      setMade({ name: res.key.name, token: res.token });
      setName("");
      setError("");
      load();
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
  }

  async function remove(k: Device) {
    if (!window.confirm(t("keys.confirm", { name: k.name }))) return;
    try {
      await api("/api/keys/" + k.id, { method: "DELETE" });
      load();
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
  }

  return (
    <section class="panel" id="keys">
      <h3>{t("keys.title")}</h3>
      <p class="muted small">{t("keys.text")}</p>
      {list && list.length > 0 && (
        <ul class="acc-users dev-list">
          {list.map((k) => (
            <li key={k.id}>
              <span class="dev-text">
                <span>{k.name}</span>
                <span class="muted small">{(k.user ? k.user.name + " · " : "") + (k.seen > k.created ? t("dev.seen", { when: ago(k.seen) }) : t("keys.unused"))}</span>
              </span>
              <div class="spacer" />
              <button type="button" onClick={() => remove(k)}>{t("acc.delete")}</button>
            </li>
          ))}
        </ul>
      )}
      {made && (
        <div class="key-made">
          <p>{t("keys.made", { name: made.name })}</p>
          <input type="text" readOnly value={made.token} onFocus={(e) => (e.target as HTMLInputElement).select()} />
        </div>
      )}
      <form class="key-form" onSubmit={create}>
        <label>{t("keys.name")}
          <input type="text" required maxLength={64} placeholder={t("keys.namePlaceholder")} value={name}
            onInput={(e) => setName((e.target as HTMLInputElement).value)} />
        </label>
        <div class="actions">
          <div class="spacer" />
          <button type="submit" class="primary">{t("keys.create")}</button>
        </div>
      </form>
      <p class="error" hidden={!error}>{error}</p>
    </section>
  );
}
