// The account page: one's profile (name, language), password, logged-in devices and logout; for an
// administrator, the users, everyone's devices, the API keys and the settings.
import { useEffect, useState } from "preact/hooks";
import { api, errorText, json } from "../shared/api";
import { pickLang, setLang, t } from "../shared/i18n";
import type { Lang } from "../shared/i18n";
import type { AccessKind, Me } from "../shared/session";
import { ApiKeys, Devices, QuickConnect } from "./Devices";
import { Settings } from "./Settings";

const KINDS: AccessKind[] = ["dvd", "bluray", "cd"];

function value(e: Event): string {
  return (e.target as HTMLInputElement).value;
}

function Profile({ me, onChange }: { me: Me; onChange(me: Me): void }) {
  const [name, setName] = useState(me.name);
  const [lang, setLangValue] = useState<string>(me.lang);
  const [note, setNote] = useState({ text: "", error: false });

  async function save(e: Event) {
    e.preventDefault();
    try {
      const next = await api<Me>("/api/me", json("PUT", { name: name.trim(), lang }));
      if (next.lang) setLang(next.lang as Lang, true);
      else {
        try {
          localStorage.removeItem("streamisoLang");
        } catch {
          /* ignore */
        }
        setLang(pickLang(navigator.languages && navigator.languages.length ? navigator.languages : [navigator.language]));
      }
      onChange(next);
      setNote({ text: t("acc.saved"), error: false });
    } catch (err) {
      setNote({ text: errorText(err, t("ed.saveFailed")), error: true });
    }
  }

  return (
    <form class="panel" onSubmit={save}>
      <h3>{t("acc.profile")}</h3>
      <label>{t("acc.name")}
        <input id="me-name" type="text" required maxLength={64} value={name} onInput={(e) => setName(value(e))} />
      </label>
      <label>{t("acc.lang")}
        <select id="me-lang" value={lang} onChange={(e) => setLangValue(value(e))}>
          <option value="">{t("acc.langBrowser")}</option>
          <option value="en" lang="en">English</option>
          <option value="pt-BR" lang="pt-BR">Português (Brasil)</option>
        </select>
      </label>
      <p class={note.error ? "error" : "acc-ok"} hidden={!note.text}>{note.text}</p>
      <div class="actions">
        <div class="spacer" />
        <button type="submit" class="primary">{t("save")}</button>
      </div>
    </form>
  );
}

function Password({ jellyfin }: { jellyfin: boolean }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [note, setNote] = useState({ text: "", error: false });

  async function save(e: Event) {
    e.preventDefault();
    if (next !== confirm) {
      setNote({ text: t("acc.mismatch"), error: true });
      return;
    }
    try {
      await api("/api/me/password", json("POST", { current, new: next }));
      setCurrent("");
      setNext("");
      setConfirm("");
      setNote({ text: t("acc.passwordChanged"), error: false });
    } catch (err) {
      setNote({ text: errorText(err, t("ed.saveFailed")), error: true });
    }
  }

  if (jellyfin) {
    return (
      <section class="panel">
        <h3>{t("acc.changePassword")}</h3>
        <p class="muted">{t("acc.jellyfinPassword")}</p>
      </section>
    );
  }

  return (
    <form class="panel" onSubmit={save} autocomplete="off">
      <h3>{t("acc.changePassword")}</h3>
      <label>{t("acc.current")}
        <input type="password" autocomplete="current-password" required value={current} onInput={(e) => setCurrent(value(e))} />
      </label>
      <label>{t("acc.new")}
        <input type="password" autocomplete="new-password" required minLength={4} value={next} onInput={(e) => setNext(value(e))} />
      </label>
      <label>{t("acc.confirm")}
        <input type="password" autocomplete="new-password" required value={confirm} onInput={(e) => setConfirm(value(e))} />
      </label>
      <p class={note.error ? "error" : "acc-ok"} hidden={!note.text}>{note.text}</p>
      <div class="actions">
        <div class="spacer" />
        <button type="submit" class="primary">{t("acc.changePassword")}</button>
      </div>
    </form>
  );
}

/** One account in the administrator's form: new (user null) or an existing one. */
function UserForm({ user, me, onDone }: { user: Me | null; me: Me; onDone(): void }) {
  const [name, setName] = useState(user ? user.name : "");
  const [password, setPassword] = useState("");
  const [admin, setAdmin] = useState(user ? user.admin : false);
  const [canEdit, setCanEdit] = useState(user ? user.can_edit : false);
  const [kinds, setKinds] = useState<AccessKind[]>(user ? user.kinds : KINDS.slice());
  const [error, setError] = useState("");

  function toggleKind(k: AccessKind) {
    setKinds((list) => (list.indexOf(k) === -1 ? list.concat(k) : list.filter((x) => x !== k)));
  }

  async function save(e: Event) {
    e.preventDefault();
    const body: Record<string, unknown> = { name: name.trim(), admin, can_edit: canEdit, kinds };
    if (password || !user) body.password = password;
    try {
      await api(user ? "/api/users/" + user.id : "/api/users", json(user ? "PUT" : "POST", body));
      onDone();
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
  }

  async function remove() {
    if (!user || !window.confirm(t("acc.confirmDelete", { name: user.name }))) return;
    try {
      await api("/api/users/" + user.id, { method: "DELETE" });
      onDone();
    } catch (err) {
      setError(errorText(err, t("ed.saveFailed")));
    }
  }

  const self = user !== null && user.id === me.id;
  return (
    <form class="acc-user-form" onSubmit={save} autocomplete="off">
      <h3>{user ? t("acc.editUser", { name: user.name }) : t("acc.addUser")}</h3>
      <label>{t("acc.name")}
        <input type="text" required maxLength={64} value={name} onInput={(e) => setName(value(e))} />
      </label>
      {user?.jellyfin ? <p class="muted small">{t("acc.jellyfinUser")}</p> : (
        <label>{user ? t("acc.newPassword") : t("acc.password")}
          <input type="password" autocomplete="new-password" required={!user} minLength={4} value={password}
            onInput={(e) => setPassword(value(e))} />
        </label>
      )}
      <label class="check"><input type="checkbox" checked={admin} disabled={self}
        onChange={(e) => setAdmin((e.target as HTMLInputElement).checked)} /> {t("acc.admin")}</label>
      <label class="check" hidden={admin}><input type="checkbox" checked={canEdit}
        onChange={(e) => setCanEdit((e.target as HTMLInputElement).checked)} /> {t("acc.canEdit")}</label>
      <div hidden={admin}>
        <label>{t("acc.kinds")}</label>
        <div class="acc-kinds">
          {KINDS.map((k) => (
            <label key={k} class="check"><input type="checkbox" checked={kinds.indexOf(k) !== -1} onChange={() => toggleKind(k)} /> {t(("kind." + k) as "kind.dvd")}</label>
          ))}
        </div>
      </div>
      <p class="error" hidden={!error}>{error}</p>
      <div class="actions">
        {user && !self && <button type="button" class="danger" onClick={remove}>{t("acc.delete")}</button>}
        <div class="spacer" />
        <button type="button" onClick={onDone}>{t("cancel")}</button>
        <button type="submit" class="primary">{user ? t("save") : t("acc.create")}</button>
      </div>
    </form>
  );
}

function Users({ me }: { me: Me }) {
  const [users, setUsers] = useState<Me[]>([]);
  const [editing, setEditing] = useState<Me | "new" | null>(null);

  const load = () => api<{ users: Me[] }>("/api/users").then((res) => setUsers(res.users), () => {});
  useEffect(() => {
    load();
  }, []);

  return (
    <section class="panel">
      <h3>{t("acc.users")}</h3>
      {editing ? (
        <UserForm key={editing === "new" ? "new" : editing.id} user={editing === "new" ? null : editing} me={me}
          onDone={() => {
            setEditing(null);
            load();
          }} />
      ) : (
        <>
          <ul class="acc-users">
            {users.map((u) => (
              <li key={u.id}>
                <span class="avatar" aria-hidden="true">{u.name.charAt(0).toUpperCase()}</span>
                <span>{u.name}{u.id === me.id ? " (" + t("acc.you") + ")" : ""}</span>
                {u.admin && <span class="tag">{t("acc.admin")}</span>}
                {u.jellyfin && <span class="tag tag-muted">Jellyfin</span>}
                <div class="spacer" />
                <button type="button" onClick={() => setEditing(u)}>{t("acc.edit")}</button>
              </li>
            ))}
          </ul>
          <div class="actions">
            <div class="spacer" />
            <button type="button" class="primary" onClick={() => setEditing("new")}>{t("acc.addUser")}</button>
          </div>
        </>
      )}
    </section>
  );
}

export function Account({ me: first }: { me: Me }) {
  const [me, setMe] = useState(first);
  const [devices, setDevices] = useState(0); // Quick Connect adds a device: the list reloads

  useEffect(() => { // a link with a Quick Connect code (/account?code=) opens at it
    if (new URLSearchParams(window.location.search).has("code")) document.getElementById("quickconnect")?.scrollIntoView();
  }, []);

  async function logout() {
    await fetch("/api/auth/logout", { method: "POST" }).catch(() => {});
    window.location.replace("/login");
  }

  return (
    <>
      <header>
        <h1 class="brand"><a href="/"><img src="/static/logo.svg" alt="StreamISO" class="logo" /></a></h1>
        <div class="spacer" />
        <a class="btn" href="/">{t("acc.library")}</a>
        <button type="button" id="logout" onClick={logout}>{t("acc.logout")}</button>
      </header>
      <main class="acc-page">
        <h2>{t("acc.title")}</h2>
        <Profile me={me} onChange={setMe} />
        <Password jellyfin={!!me.jellyfin} />
        <QuickConnect onDone={() => setDevices((v) => v + 1)} />
        <Devices everyone={me.admin} version={devices} />
        {me.admin && <Users me={me} />}
        {me.admin && <ApiKeys />}
        {me.admin && <Settings />}
      </main>
    </>
  );
}
