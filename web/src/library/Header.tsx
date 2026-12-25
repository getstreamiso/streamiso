// The bar on top, on every page of the library (a disc's, a person's and a genre's open under it): the logo, a tab for the favorites and one for each library, the search, and the user's
// button, whose menu holds the account, the settings, Refresh and the rest.
import type { Ref } from "preact";
import { useEffect, useRef } from "preact/hooks";
import { t } from "../shared/i18n";
import type { IconName } from "../shared/icons";
import { Icon } from "../shared/icons";
import type { Me } from "../shared/session";

export interface TabEntry {
  key: string;
  label: string;
  icon: IconName;
}

interface Props {
  tabs: TabEntry[];
  active: string;
  onTab(key: string): void;
  /** The search box shows while open, or while it holds a text. */
  searchOpen: boolean;
  filter: string;
  filterRef: Ref<HTMLInputElement>;
  onFilter(text: string): void;
  onSearch(open: boolean): void;
  /** Opens the user's menu under the button. */
  onUser(anchor: HTMLElement): void;
  me: Me;
}

export function Header(p: Props) {
  const searching = p.searchOpen || p.filter !== "";
  // its height, for the pages that open under it (--top): it wraps on a narrow screen
  const bar = useRef<HTMLElement>(null);
  useEffect(() => {
    const el = bar.current;
    if (!el) return;
    const measure = () => document.documentElement.style.setProperty("--top", el.offsetHeight + "px");
    measure();
    const seen = new ResizeObserver(measure);
    seen.observe(el);
    return () => seen.disconnect();
  }, []);
  return (
    <header class="topbar" ref={bar}>
      <h1 class="brand"><img src="/static/logo.svg" alt="StreamISO" class="logo" /></h1>
      <nav class="tabs" role="tablist" aria-label={t("tabs.label")}>
        {p.tabs.map((tab) => (
          <button
            key={tab.key}
            type="button"
            role="tab"
            class="tab nav"
            aria-selected={!searching && tab.key === p.active ? "true" : "false"}
            onClick={() => {
              p.onFilter("");
              p.onSearch(false);
              p.onTab(tab.key);
            }}
          ><Icon name={tab.icon} />{tab.label}</button>
        ))}
      </nav>
      <div class="spacer" />
      {searching ? (
        <input
          id="filter"
          class="nav"
          ref={p.filterRef}
          type="search"
          placeholder={t("filter")}
          aria-label={t("search")}
          autocomplete="off"
          value={p.filter}
          onInput={(e) => p.onFilter((e.target as HTMLInputElement).value)}
          onBlur={() => { if (!p.filter) p.onSearch(false); }}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.preventDefault();
              p.onFilter("");
              p.onSearch(false);
            }
          }}
        />
      ) : (
        <button id="search" type="button" class="icon nav" title={t("search")} aria-label={t("search")} onClick={() => p.onSearch(true)}>
          <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path fill="currentColor" d="M15.5 14h-.79l-.28-.27A6.47 6.47 0 0 0 16 9.5 6.5 6.5 0 1 0 9.5 16c1.61 0 3.09-.59 4.23-1.57l.27.28v.79l5 4.99L20.49 19l-4.99-5zm-6 0C7.01 14 5 11.99 5 9.5S7.01 5 9.5 5 14 7.01 14 9.5 11.99 14 9.5 14z" /></svg>
        </button>
      )}
      <button
        id="user"
        type="button"
        class="icon nav"
        aria-haspopup="menu"
        title={p.me.name}
        aria-label={t("header.user", { name: p.me.name })}
        onClick={(e) => p.onUser(e.currentTarget as HTMLElement)}
      >
        <span class="avatar" aria-hidden="true">{p.me.name.charAt(0).toUpperCase()}</span>
      </button>
    </header>
  );
}
