// The libraries, as in Jellyfin: each has a name, a kind (video: DVD and Blu-ray images; music: audio CD
// images) and folders, chosen in a browser of the folders Docker gives StreamISO (GET /api/folders). They are
// saved with the other settings (PUT /api/settings, "libraries"); the catalog scans the new folders at once.
import type { ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import { api, errorText } from "../shared/api";
import { t } from "../shared/i18n";
import { Icon, LIBRARY_ICONS, suggestLibraryIcon } from "../shared/icons";
import { Modal } from "../library/Modal";

export interface Library {
  name: string;
  kind: string;
  folders: string[];
  /** One of LIBRARY_ICONS; "" follows the name (suggestLibraryIcon). */
  icon: string;
}

interface FolderList {
  root: string;
  path: string;
  parent: string;
  folders: { name: string; path: string }[];
  more: boolean;
}

export const loadFolders = (path: string) =>
  api<FolderList>("/api/folders" + (path ? "?path=" + encodeURIComponent(path) : ""));

const kindName = (kind: string) => t(("lib.kind." + kind) as "lib.kind.video");
const defaultName = (kind: string) => t(("lib.name." + kind) as "lib.name.video");

/** A window to choose a folder: it opens at the media root; a click opens a folder, Choose takes the one open. */
export function FolderPicker({ open, start, onPick, onClose }: {
  open: boolean;
  start: string;
  onPick(path: string): void;
  onClose(): void;
}) {
  const [list, setList] = useState<FolderList | null>(null);
  const [error, setError] = useState("");

  function go(path: string) {
    setError("");
    loadFolders(path).then(setList, (err) => {
      if (path) go(""); // a folder that is gone: back to the root
      else setError(errorText(err, t("lib.foldersFailed")));
    });
  }

  useEffect(() => {
    if (!open) return;
    setList(null);
    go(start);
    const html = document.documentElement;
    html.classList.add("modal-open");
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => {
      html.classList.remove("modal-open");
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const atRoot = list && list.path === list.root;
  return (
    <Modal id="folder-picker" labelledBy="fp-heading" open={open} onClose={onClose}>
      <div class="panel fp-panel">
        <h2 id="fp-heading">{t("lib.pickTitle")}</h2>
        <p class="muted small">{t("lib.pickHelp")}</p>
        <p class="fp-path"><code>{list ? list.path : "…"}</code></p>
        <ul class="fp-list">
          {list && list.parent && (
            <li><button type="button" onClick={() => go(list.parent)}>&#x2191; {t("lib.up")}</button></li>
          )}
          {list && list.folders.map((f) => (
            <li key={f.path}><button type="button" onClick={() => go(f.path)}>&#x1F4C1; {f.name}</button></li>
          ))}
        </ul>
        {list && !list.folders.length && (
          <p class="muted small">{atRoot ? t("lib.rootEmpty") : t("lib.noSubfolders")}</p>
        )}
        {list && list.more && <p class="muted small">{t("lib.moreFolders")}</p>}
        <p class="error" hidden={!error}>{error}</p>
        <div class="actions">
          <button type="button" onClick={onClose}>{t("cancel")}</button>
          <div class="spacer" />
          <button type="button" class="primary" disabled={!list} onClick={() => list && onPick(list.path)}>
            {t("lib.choose")}
          </button>
        </div>
      </div>
    </Modal>
  );
}

/** The icon of a library's tab: Automatic (the one its name suggests, which follows the name as it is typed) or
 * one chosen. */
function IconChoice({ library, onChange }: { library: Library; onChange(icon: string): void }) {
  const suggested = suggestLibraryIcon(library.name, library.kind);
  const icon = (LIBRARY_ICONS as readonly string[]).indexOf(library.icon) !== -1 ? library.icon : "";
  const choice = (value: string, label: string, children: ComponentChildren) => (
    <button key={value || "auto"} type="button" role="radio" aria-checked={icon === value ? "true" : "false"}
      class={"lib-icon" + (value ? "" : " auto")} title={label} aria-label={label} onClick={() => onChange(value)}>{children}</button>
  );
  return (
    <div class="set-field">
      <label>{t("lib.iconLabel")}</label>
      <div class="lib-icons" role="radiogroup" aria-label={t("lib.iconLabel")}>
        {choice("", t("lib.iconAuto"), <><Icon name={suggested} /><span>{t("lib.iconAuto")}</span></>)}
        {LIBRARY_ICONS.map((ic) => choice(ic, t(("lib.icon." + ic) as "lib.icon.movie"), <Icon name={ic} />))}
      </div>
      <p class="muted small">{t("lib.iconHelp")}</p>
    </div>
  );
}

/** The list of libraries, to add, rename, change and remove; onChange gets the whole new list. */
export function LibraryEditor({ libraries, kinds, onChange }: {
  libraries: Library[];
  kinds: string[];
  onChange(libraries: Library[]): void;
}) {
  const [pickFor, setPickFor] = useState<number | null>(null);

  const change = (i: number, c: Partial<Library>) =>
    onChange(libraries.map((l, j) => (j === i ? { ...l, ...c } : l)));

  function setKind(i: number, kind: string) {
    const l = libraries[i];
    // a name the user has not changed follows the kind
    const name = kinds.some((k) => defaultName(k) === l.name) ? defaultName(kind) : l.name;
    change(i, { kind, name });
  }

  function add() {
    const kind = libraries.some((l) => l.kind === "video") && kinds.includes("music") ? "music" : kinds[0] || "video";
    onChange([...libraries, { name: defaultName(kind), kind, folders: [], icon: "" }]);
    setPickFor(libraries.length); // straight to the first folder
  }

  function pick(path: string) {
    const i = pickFor!;
    setPickFor(null);
    const l = libraries[i];
    if (l && !l.folders.includes(path)) change(i, { folders: [...l.folders, path] });
  }

  const picking = pickFor !== null ? libraries[pickFor] : null;
  return (
    <>
      {!libraries.length && <p class="muted small" id="lib-none">{t("lib.none")}</p>}
      <ul class="lib-list">
        {libraries.map((l, i) => (
          <li key={i} class="lib-item">
            <div class="set-grid">
              <div class="set-field">
                <label for={"lib-name-" + i}>{t("lib.nameLabel")}</label>
                <input id={"lib-name-" + i} type="text" required maxLength={60} value={l.name}
                  onInput={(e) => change(i, { name: (e.target as HTMLInputElement).value })} />
              </div>
              <div class="set-field">
                <label for={"lib-kind-" + i}>{t("lib.kindLabel")}</label>
                <select id={"lib-kind-" + i} value={l.kind} onChange={(e) => setKind(i, (e.target as HTMLSelectElement).value)}>
                  {kinds.map((k) => <option key={k} value={k}>{kindName(k)}</option>)}
                </select>
              </div>
            </div>
            <p class="muted small">{t(("lib.kindHelp." + l.kind) as "lib.kindHelp.video")}</p>
            <IconChoice library={l} onChange={(icon) => change(i, { icon })} />
            <ul class="lib-folders">
              {l.folders.map((f) => (
                <li key={f}>
                  <code>{f}</code>
                  <button type="button" title={t("lib.removeFolder")} aria-label={t("lib.removeFolder")}
                    onClick={() => change(i, { folders: l.folders.filter((x) => x !== f) })}>&#x2715;</button>
                </li>
              ))}
            </ul>
            {!l.folders.length && <p class="error small">{t("lib.noFolder")}</p>}
            <div class="actions lib-actions">
              <button type="button" onClick={() => setPickFor(i)}>{t("lib.addFolder")}</button>
              <div class="spacer" />
              <button type="button" class="danger" onClick={() => onChange(libraries.filter((_, j) => j !== i))}>
                {t("lib.remove")}
              </button>
            </div>
          </li>
        ))}
      </ul>
      <div class="actions">
        <button type="button" id="lib-add" onClick={add}>{t("lib.add")}</button>
      </div>
      <FolderPicker open={picking !== null} start={picking && picking.folders.length ? picking.folders[picking.folders.length - 1] : ""}
        onPick={pick} onClose={() => setPickFor(null)} />
    </>
  );
}
