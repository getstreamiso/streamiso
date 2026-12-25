// The library page: a tab for the favorites and one for each library, the discs as cards with a menu each, and
// the windows (the editor). A season's card opens its discs right after it.
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Disc, LibraryAnswer } from "../shared/types";
import { api, json, SESSION } from "../shared/api";
import { hideAppSplash } from "../shared/appSplash";
import type { SplashDisc } from "../shared/DiscSplash";
import { DiscSplash, handSplash } from "../shared/DiscSplash";
import { focusQuietly } from "../shared/format";
import { t, tParts } from "../shared/i18n";
import type { IconName } from "../shared/icons";
import { libraryIcon } from "../shared/icons";
import type { DiscActions } from "./Cards";
import { DiscItem, discMenu, GroupItem } from "./Cards";
import type { Item, Prefs, SortKey, Tab } from "./catalog";
import { discCount, isGroup, layout } from "./catalog";
import { DiscPage } from "./DiscPage";
import { BrowsePage } from "./BrowsePage";

/** What shows over the library, a step in the history each: a disc's page, a genre's, a person's. */
type Layer = { disc: string } | { genre: string } | { person: number };
import { Editor } from "./Editor";
import { Header } from "./Header";
import type { TabEntry } from "./Header";
import type { MenuEntry, OpenMenu } from "./Menu";
import { Menu } from "./Menu";
import { focusCard, focusGroup, move } from "./navigation";
import { loadPrefs, markPlaying, savePrefs, stopIfWeStartedIt } from "./prefs";
import type { Places } from "./unfold";
import { fold, places, settle } from "./unfold";
import { returnHere } from "../shared/returnTo";
import { pageTitle } from "../shared/pageTitle";
import type { Me } from "../shared/session";

interface Data {
  discs: Disc[];
  genres: string[];
  aliases: Record<string, string>;
  folders: string[];
  libraries: LibraryAnswer["libraries"];
  tmdb: boolean;
  musicbrainz: boolean;
}

const FAVORITES = "favorites";
const LIBRARY = "library=";

const LAST_TAB = "streamisoTab";

/** What an address shows, each page having its own so it can be kept as a bookmark: /favorites, /library/<name>,
 * /disc/<id>, /genre/<tag>, /person/<id>, and ?q= for a search. */
interface Route {
  tab: string | null; // a tab's key, or null for the plain address (the tab chosen last)
  layer: Layer | null;
  q: string;
}

function parseRoute(): Route {
  const parts = window.location.pathname.split("/").filter(Boolean).map((p) => {
    try {
      return decodeURIComponent(p);
    } catch {
      return p;
    }
  });
  const q = new URLSearchParams(window.location.search).get("q") || "";
  const [kind, value] = parts;
  if (kind === "favorites") return { tab: FAVORITES, layer: null, q };
  if (kind === "library" && value) return { tab: LIBRARY + value, layer: null, q };
  if (kind === "disc" && value) return { tab: null, layer: { disc: value }, q };
  if (kind === "genre" && value) return { tab: null, layer: { genre: value }, q };
  if (kind === "person" && Number(value) > 0) return { tab: null, layer: { person: Number(value) }, q };
  return { tab: null, layer: null, q };
}

function tabPath(key: string): string {
  return key === FAVORITES ? "/favorites" : "/library/" + encodeURIComponent(key.slice(LIBRARY.length));
}

function layerPath(l: Layer): string {
  if ("disc" in l) return "/disc/" + encodeURIComponent(l.disc);
  if ("genre" in l) return "/genre/" + encodeURIComponent(l.genre);
  return "/person/" + l.person;
}

function withQuery(path: string, q: string): string {
  return q.trim() ? path + "?q=" + encodeURIComponent(q) : path;
}

/** The tab chosen last, for the plain address (where the player goes back to). */
function lastTab(): string {
  try {
    return localStorage.getItem(LAST_TAB) || "";
  } catch {
    return "";
  }
}


/** What the splash of a disc that opens shows. */
function splashOf(d: Disc): SplashDisc {
  return {
    name: d.title, kind: d.kind, cover: "/api/cover/" + d.id + "?v=" + d.cover_v,
    year: d.year, season: d.season, disc: d.disc, coverFill: d.cover_fill, backdrop: d.backdrop, logo: d.logo,
  };
}

function sectionKey(sec: { progress: boolean; items: Item[] }): string {
  return sec.progress ? "progress" : "kind:" + (isGroup(sec.items[0]) ? "dvd" : sec.items[0].kind);
}

function tabOf(key: string): Tab {
  return key === FAVORITES ? { favorites: true } : { library: key.slice(LIBRARY.length) };
}

const SORTS: SortKey[] = ["title", "year-desc", "year-asc", "added", "series"];
const SORT_LABEL: Record<SortKey, "sort.title" | "sort.yearDesc" | "sort.yearAsc" | "sort.added" | "sort.series"> = {
  title: "sort.title", "year-desc": "sort.yearDesc", "year-asc": "sort.yearAsc", added: "sort.added", series: "sort.series",
};

declare global {
  interface Window {
    /** Added by the Android app to its WebView. */
    StreamIsoAndroid?: { changeServer?: () => void };
  }
}

export function Library({ me }: { me: Me }) {
  const [data, setData] = useState<Data | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const [prefs, setPrefs] = useState<Prefs>(loadPrefs);
  const start = useMemo(parseRoute, []);
  const [filter, setFilter] = useState(start.q);
  const [searchOpen, setSearchOpen] = useState(!!start.q);
  const [tabKey, setTabKey] = useState(() => start.tab || lastTab());
  const [menu, setMenu] = useState<OpenMenu | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null); // the season whose discs show after its card
  const [editingId, setEditingId] = useState<string | null>(null);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [opening, setOpening] = useState<Disc | null>(null); // its splash screen shows
  const [layer, setLayer] = useState<Layer | null>(start.layer); // the page open over the library
  const [rescanning, setRescanning] = useState(false);

  const gridRef = useRef<HTMLDivElement>(null);
  const filterRef = useRef<HTMLInputElement>(null);
  const unfolding = useRef<{ before: Places; group: string | null } | null>(null);
  const folding = useRef(false);
  const firstLoad = useRef(true);
  // after the next render: what gets the focus
  const focusNext = useRef<{ id?: string; group?: string; inGroup?: string } | null>(null);

  const discs = data ? data.discs : [];
  const aliases = data ? data.aliases : {};
  const editing = editingId ? discs.find((d) => d.id === editingId) || null : null;
  const page = layer && "disc" in layer ? discs.find((d) => d.id === layer.disc) || null : null;

  async function load(): Promise<void> {
    try {
      const res = await api<LibraryAnswer>("/api/discs");
      setLoadFailed(false);
      setData({
        discs: res.discs, genres: res.genres, aliases: res.genre_aliases || {}, folders: res.folders || [],
        libraries: res.libraries || [], tmdb: !!res.tmdb, musicbrainz: !!res.musicbrainz,
      });
      hideAppSplash();
    } catch {
      setLoadFailed(true);
      hideAppSplash();
    }
  }

  useEffect(() => {
    stopIfWeStartedIt();
    load();
    // When returning through the browser's history the page can reappear without reloading.
    const onShow = () => {
      setOpening(null);
      stopIfWeStartedIt();
    };
    // A page over the library is a step in the history: Back (the browser's, a TV remote's) closes it.
    const onPop = () => {
      const route = parseRoute();
      if (route.tab) setTabKey(route.tab);
      setFilter(route.q);
      if (route.q) setSearchOpen(true);
      setLayer((open) => {
        if (open && "disc" in open && !route.layer) focusNext.current = { id: open.disc };
        return route.layer;
      });
    };
    window.addEventListener("pageshow", onShow);
    window.addEventListener("popstate", onPop);
    return () => {
      window.removeEventListener("pageshow", onShow);
      window.removeEventListener("popstate", onPop);
    };
  }, []);

  // The tabs: the favorites, then the libraries in the order of the settings. One that is gone (renamed,
  // removed) gives way to the first library.
  const tabs: TabEntry[] = [{ key: FAVORITES, label: t("tabs.favorites"), icon: "heart" as IconName }].concat(
    (data ? data.libraries : []).map((l) => ({ key: LIBRARY + l.name, label: l.name, icon: libraryIcon(l) })));
  const fallback = tabs.length > 1 ? tabs[1].key : FAVORITES;
  const activeKey = tabs.some((x) => x.key === tabKey) ? tabKey : fallback;
  const tab = tabOf(activeKey);
  const tabLabel = (tabs.find((x) => x.key === activeKey) || tabs[0]).label;

  // The plain address, or a tab that is gone, takes the address of the tab shown, once the tabs are known.
  useEffect(() => {
    if (data && !layer && window.location.pathname !== tabPath(activeKey)) {
      history.replaceState(null, "", withQuery(tabPath(activeKey), filter));
    }
  }, [data]);

  // The browser tab's title: the page open, else the tab (a person's page names its person once it has loaded it).
  useEffect(() => {
    if (layer && "person" in layer) return;
    if (layer && "genre" in layer) pageTitle(aliases[layer.genre] || layer.genre);
    else if (layer && "disc" in layer) pageTitle(page ? page.title : "");
    else if (data) pageTitle(filter.trim() ? t("search.results", { text: filter.trim() }) : tabLabel);
  }, [layer, page, data, activeKey, filter]);

  function chooseTab(key: string) {
    setTabKey(key);
    setLayer(null); // a page open under the bar gives way to the tab
    history.replaceState(null, "", withQuery(tabPath(key), filter));
    try {
      localStorage.setItem(LAST_TAB, key);
    } catch {
      /* the address keeps it anyway */
    }
    window.scrollTo(0, 0);
  }

  // A search typed while a page is open shows the library's results: the page gives way.
  function search(text: string) {
    if (text && layer) setLayer(null);
    if (text || !layer) history.replaceState(null, "", withQuery(tabPath(activeKey), text));
    setFilter(text);
  }

  function changePrefs(change: Partial<Prefs>) {
    setPrefs((p) => {
      const next = { ...p, ...change };
      savePrefs(next);
      return next;
    });
  }

  // ------------------------------------------------------------------ what is shown
  const searching = filter.trim() !== "";
  const view = useMemo(() => layout(discs, tab, prefs, filter, aliases), [discs, activeKey, prefs, filter, aliases]);
  const expandedShown = !!expanded && view.sections.some((sec) => sec.items.some((it) => isGroup(it) && it.key === expanded));

  // A season no longer shown (filtered out, its discs edited away, another tab) closes.
  useEffect(() => {
    if (expanded && !expandedShown) setExpanded(null);
  }, [expanded, expandedShown]);

  // Right after a season opens or closes, the cards slide from where they were.
  useLayoutEffect(() => {
    const u = unfolding.current;
    unfolding.current = null;
    if (u) settle(gridRef.current, u.before, u.group);
  }, [expanded]);

  // While a window is open, only it scrolls: the page behind would add a second scroll bar.
  useEffect(() => {
    document.documentElement.classList.toggle("modal-open", !!editing || pickerOpen || !!layer);
    document.documentElement.classList.toggle("layer-open", !!layer);
  }, [editing, pickerOpen, layer]);

  // A page whose disc is gone (removed, renamed away) closes.
  useEffect(() => {
    if (data && layer && "disc" in layer && !page) closePage();
  }, [data, layer, page]);

  useEffect(() => {
    const f = focusNext.current;
    if (f) {
      focusNext.current = null;
      if (f.inGroup) {
        const first = gridRef.current?.querySelector<HTMLElement>('.item[data-in-group="' + f.inGroup.replace(/["\\]/g, "\\$&") + '"] .card');
        if (first) {
          focusQuietly(first);
          // once they are out of its card, the season's discs come into view if they open below it
          setTimeout(() => first.scrollIntoView({ block: "nearest", behavior: "smooth" }), 450);
        }
      } else if (f.group) {
        focusGroup(gridRef.current, f.group);
      } else if (f.id) {
        focusCard(gridRef.current, f.id);
      }
    }
    if (data && firstLoad.current) {
      firstLoad.current = false;
      if (!editing) gridRef.current?.querySelector<HTMLElement>(".card")?.focus();
    }
  });

  // ------------------------------------------------------------------ actions
  function updateDisc(id: string, change: Partial<Disc>) {
    setData((dt) => dt && { ...dt, discs: dt.discs.map((d) => (d.id === id ? { ...d, ...change } : d)) });
  }

  const actions: DiscActions = {
    open(d) {
      push({ disc: d.id });
    },
    openGenre(tag) {
      push({ genre: tag });
    },
    openPerson(id) {
      push({ person: id });
    },
    play(d, resume, start) {
      setOpening(d);
      returnHere();
      api<{ player_url: string }>(SESSION + "/play/" + d.id, json("POST", { resume: !!resume && !start, ...start })).then((res) => {
        markPlaying();
        handSplash(splashOf(d));
        // Give VLC a moment to start before opening the stream.
        setTimeout(() => { window.location.href = res.player_url; }, 1200);
      }, () => {
        setOpening(null);
        alert(t("playFailed"));
      });
    },
    toggleWatched(d) {
      const want = !d.watched;
      updateDisc(d.id, { watched: want });
      api("/api/disc/" + d.id + "/watched", json("POST", { watched: want })).then(null, () => {
        updateDisc(d.id, { watched: !want });
        alert(t("saveFailedRetry"));
      });
    },
    toggleFavorite(d) {
      const want = !d.favorite;
      updateDisc(d.id, { favorite: want });
      api("/api/disc/" + d.id + "/favorite", json("POST", { favorite: want })).then(null, () => {
        updateDisc(d.id, { favorite: !want });
        alert(t("saveFailedRetry"));
      });
    },
    edit: me.can_edit ? (d) => setEditingId(d.id) : null,
    menu(d, anchor, inProgress, back) {
      setMenu({ anchor, back, heading: d.title, entries: discMenu(d, actions, inProgress) });
    },
    // Forgets where the disc was left: it leaves "Continue watching" and next time starts over.
    forgetResume(d) {
      updateDisc(d.id, { resume: null });
      api("/api/disc/" + d.id + "/resume/clear", { method: "POST" }).then(load, load);
    },
  };

  function push(next: Layer) {
    history.pushState({ pushed: true }, "", layerPath(next));
    setLayer(next);
  }

  // Back to what was under the page; a page opened from its address has nothing under it: its tab shows.
  function closePage() {
    if (history.state && history.state.pushed) {
      history.back(); // popstate closes it
    } else {
      history.replaceState(null, "", withQuery(tabPath(activeKey), filter));
      setLayer(null);
    }
  }

  // A season's card opens its discs right after it, or closes them; another season open closes first.
  async function toggleSeason(key: string) {
    if (folding.current) return;
    const open = expanded;
    if (open) {
      folding.current = true;
      await fold(gridRef.current, open);
      folding.current = false;
    }
    const next = open === key ? null : key;
    unfolding.current = { before: places(gridRef.current), group: next };
    focusNext.current = next ? { inGroup: next } : { group: key };
    setExpanded(next);
  }

  async function closeEditor(saved: boolean) {
    const id = editingId;
    setEditingId(null);
    setPickerOpen(false);
    if (saved) await load();
    if (id && !layer) focusNext.current = { id }; // over the disc's page, its own buttons keep the focus
  }

  function rescan() {
    setRescanning(true);
    api("/api/rescan", { method: "POST" }).then(load).then(() => setRescanning(false), () => setRescanning(false));
  }

  async function logout() {
    await fetch("/api/auth/logout", { method: "POST" }).catch(() => {});
    window.location.replace("/login");
  }

  function userMenu(anchor: HTMLElement) {
    const go = (to: string) => () => { window.location.href = to; };
    const entries: MenuEntry[] = [
      { label: t("user.account"), icon: "person", run: go("/account") },
      { label: t("qc.title"), icon: "quickConnect", run: go("/account#quickconnect") },
    ];
    if (me.admin) entries.push({ label: t("user.settings"), icon: "settings", run: go("/account#libraries") });
    entries.push({ label: rescanning ? t("user.refreshing") : t("refresh"), icon: "refresh", divided: true, run: () => { if (!rescanning) rescan(); } });
    if (onServer) entries.push({ label: t("server"), icon: "server", run: onServer });
    entries.push({ label: t("acc.logout"), icon: "logout", divided: true, run: logout });
    setMenu({ anchor, heading: me.name, entries });
  }

  function sortMenu(anchor: HTMLElement) {
    setMenu({
      anchor,
      heading: t("sortBy"),
      entries: SORTS.map((s) => ({ label: t(SORT_LABEL[s]), checked: prefs.sort === s, run: () => changePrefs({ sort: s }) })),
    });
  }

  // ------------------------------------------------------------------ keyboard (TV remote)
  const latest = useRef({ editing, expanded, discs, actions, toggleSeason, menu, page });
  latest.current = { editing, expanded, discs, actions, toggleSeason, menu, page };

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const st = latest.current;
      if (st.editing || st.menu || st.page) return; // the editor, the menus and a disc's page handle their own keys
      if (st.expanded && e.key === "Escape") {
        e.preventDefault();
        st.toggleSeason(st.expanded);
        return;
      }
      const t = e.target as HTMLElement | null;
      const tag = t && t.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") {
        if (t === filterRef.current && e.key === "ArrowDown") {
          e.preventDefault();
          gridRef.current?.querySelector<HTMLElement>(".card")?.focus();
        }
        return;
      }
      // The bar on top: left and right through its tabs and buttons, down to the cards.
      const bar = t && t.closest ? t.closest(".topbar, .tab-head") : null;
      if (bar && e.key && e.key.indexOf("Arrow") === 0) {
        e.preventDefault();
        const navs = Array.from(document.querySelectorAll<HTMLElement>(".topbar .nav, .tab-head .nav"));
        const i = navs.indexOf(t as HTMLElement);
        if (e.key === "ArrowRight" && i < navs.length - 1) navs[i + 1].focus();
        else if (e.key === "ArrowLeft" && i > 0) navs[i - 1].focus();
        else if (e.key === "ArrowDown") gridRef.current?.querySelector<HTMLElement>(".card")?.focus();
        return;
      }
      const itemEl = t && t.closest ? (t.closest(".item") as HTMLElement | null) : null;
      const disc = itemEl && itemEl.dataset.id ? st.discs.find((d) => d.id === itemEl.dataset.id) : undefined;
      if (itemEl && (e.key === "e" || e.key === "E")) {
        e.preventDefault();
        if (disc && st.actions.edit) st.actions.edit(disc);
        return;
      }
      if (itemEl && (e.key === "p" || e.key === "P")) {
        e.preventDefault();
        if (disc) st.actions.play(disc, !!disc.resume);
        return;
      }
      if (itemEl && (e.key === "w" || e.key === "W")) {
        e.preventDefault();
        if (disc) st.actions.toggleWatched(disc);
        return;
      }
      if (itemEl && (e.key === "f" || e.key === "F")) {
        e.preventDefault();
        if (disc) st.actions.toggleFavorite(disc);
        return;
      }
      // the menu key, or M: the focused disc's menu
      if (itemEl && (e.key === "ContextMenu" || e.key === "m" || e.key === "M")) {
        const more = itemEl.querySelector<HTMLElement>(".more");
        if (disc && more) {
          e.preventDefault();
          st.actions.menu(disc, more, !!itemEl.closest(".group.progress"), t as HTMLElement);
        }
        return;
      }
      if (e.key && e.key.indexOf("Arrow") === 0) {
        e.preventDefault();
        const key = e.key as "ArrowUp" | "ArrowDown" | "ArrowLeft" | "ArrowRight";
        if (gridRef.current) {
          // top of the grid: go up to the tab shown (or the search box)
          if (!move(gridRef.current, key) && key === "ArrowUp" && itemEl) {
            focusQuietly(filterRef.current || document.querySelector<HTMLElement>('.topbar .tab[aria-selected="true"]'));
          }
        }
      }
    }
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);

  const android = window.StreamIsoAndroid;
  const onServer = android && typeof android.changeServer === "function" ? () => android.changeServer!() : null;

  // ------------------------------------------------------------------ page
  let emptyMessage: any = null;
  if (loadFailed) emptyMessage = t("empty.loadFailed");
  else if (data && !data.libraries.length) emptyMessage = t("empty.noLibrary");
  else if (view.empty === "no-favorites") emptyMessage = t("empty.noFavorites");
  else if (view.empty === "none" && data) {
    emptyMessage = tParts("empty.none", {
      iso: <code>.iso</code>,
      cue: <><code>.cue</code>/<code>.bin</code></>,
      refresh: <b>{t("refresh")}</b>,
      dirs: <>{data.folders.map((f, i) => <span key={f}>{i ? ", " : ""}<code>{f}</code></span>)}</>,
    });
  } else if (view.empty === "no-match") emptyMessage = t("empty.noMatch");

  return (
    <>
      <Header
        tabs={tabs}
        active={activeKey}
        onTab={chooseTab}
        searchOpen={searchOpen}
        filter={filter}
        filterRef={filterRef}
        onFilter={search}
        onSearch={(open) => {
          setSearchOpen(open);
          if (open) setTimeout(() => filterRef.current?.focus(), 0);
        }}
        onUser={userMenu}
        me={me}
      />

      <main>
        {data && data.libraries.length > 0 && (
          <div class="tab-head">
            <h2>{searching ? t("search.results", { text: filter.trim() }) : tabLabel}</h2>
            {view.count && <span class="count muted">{view.count}</span>}
            <div class="spacer" />
            <button
              id="sort"
              type="button"
              class="icon nav"
              aria-haspopup="menu"
              title={t("sortBy") + ": " + t(SORT_LABEL[prefs.sort] || "sort.title")}
              aria-label={t("sortBy")}
              onClick={(e) => sortMenu(e.currentTarget as HTMLElement)}
            >
              <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path fill="currentColor" d="M3 18h6v-2H3v2zM3 6v2h18V6H3zm0 7h12v-2H3v2z" /></svg>
            </button>
          </div>
        )}
        <div id="grid" ref={gridRef}>
          {view.sections.map((sec) => (
            <section key={sectionKey(sec)} data-section={sectionKey(sec)} class={"group" + (sec.progress ? " progress" : "")}>
              {sec.title && <h2>{sec.title}<span class="count">{String(discCount(sec.items))}</span></h2>}
              <div class="cards" role="list">
                {sec.items.flatMap((it) => (isGroup(it)
                  ? [
                    <GroupItem key={"g:" + it.key} g={it} aliases={aliases} open={toggleSeason} expanded={expanded === it.key} />,
                    ...(expanded === it.key
                      ? it.discs.map((d) => <DiscItem key={"in:" + d.id} d={d} aliases={aliases} actions={actions} inGroup={it.key} />)
                      : []),
                  ]
                  : [<DiscItem key={it.id} d={it} aliases={aliases} actions={actions} inProgress={sec.progress} />]))}
              </div>
            </section>
          ))}
        </div>
        <p id="empty" class="muted" hidden={!emptyMessage}>{emptyMessage}</p>
      </main>

      {page && <DiscPage disc={page} aliases={aliases} actions={actions} onClose={closePage} />}
      {layer && "genre" in layer && (
        <BrowsePage key={"g:" + layer.genre} genre={layer.genre} discs={discs} aliases={aliases} actions={actions} onClose={closePage} />
      )}
      {layer && "person" in layer && (
        <BrowsePage key={"p:" + layer.person} person={layer.person} discs={discs} aliases={aliases} actions={actions} onClose={closePage} />
      )}

      {opening && (
        <DiscSplash step={0} disc={splashOf(opening)} />
      )}

      {editing && data && (
        <Editor
          key={editing.id}
          disc={editing}
          all={discs}
          knownGenres={data.genres}
          aliases={aliases}
          tmdbOn={data.tmdb}
          musicbrainzOn={data.musicbrainz}
          admin={me.admin}
          reload={load}
          onClose={closeEditor}
          onPicker={setPickerOpen}
        />
      )}

      {menu && <Menu anchor={menu.anchor} back={menu.back} heading={menu.heading} entries={menu.entries} onClose={() => setMenu(null)} />}
    </>
  );
}
