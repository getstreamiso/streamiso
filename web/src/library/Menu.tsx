// A floating menu, opened from a button: a disc's options, the user's, the order of a library. Arrow keys move
// through its entries (a TV remote), Enter picks one, Escape or a click elsewhere closes it and gives the focus
// back to the button.
import { useEffect, useLayoutEffect, useRef } from "preact/hooks";
import type { IconName } from "../shared/icons";
import { Icon } from "../shared/icons";

export interface MenuEntry {
  label: string;
  /** Drawn before the label. */
  icon?: IconName;
  /** A checked entry (the order chosen, a favorite) shows a mark. */
  checked?: boolean;
  /** Draws a line above the entry. */
  divided?: boolean;
  run(): void;
}

interface Props {
  /** The button the menu opened from: it lines up with it, and gets the focus back. */
  anchor: HTMLElement;
  /** Gets the focus back instead of the button (the card, when the remote's key opened the menu). */
  back?: HTMLElement;
  heading?: string;
  entries: MenuEntry[];
  onClose(): void;
}

export function Menu({ anchor, back, heading, entries, onClose }: Props) {
  const ref = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const a = anchor.getBoundingClientRect();
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    let left = a.right - w; // under the button, its right edges lined up
    if (left < 8) left = Math.min(a.left, window.innerWidth - w - 8);
    let top = a.bottom + 6;
    if (top + h > window.innerHeight - 8) top = Math.max(8, a.top - h - 6); // no room below: above it
    // placed before it shows: a hidden entry could not take the focus
    el.style.top = top + "px";
    el.style.left = Math.max(8, left) + "px";
    el.style.visibility = "visible";
    el.querySelector<HTMLElement>("[role=menuitem]")?.focus();
  }, [anchor]);

  useEffect(() => {
    function outside(e: Event) {
      if (ref.current && !ref.current.contains(e.target as Node) && !anchor.contains(e.target as Node)) close();
    }
    document.addEventListener("pointerdown", outside, true);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      window.removeEventListener("resize", close);
    };
  }, []);

  function close() {
    onClose();
    (back || anchor).focus();
  }

  function pick(entry: MenuEntry) {
    close();
    entry.run();
  }

  function onKey(e: KeyboardEvent) {
    e.stopPropagation(); // the page's keys (the arrows between the cards) wait while it is open
    const items = Array.from(ref.current?.querySelectorAll<HTMLElement>("[role=menuitem]") || []);
    const i = items.indexOf(document.activeElement as HTMLElement);
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const next = e.key === "ArrowDown" ? (i + 1) % items.length : (i - 1 + items.length) % items.length;
      items[next]?.focus();
    } else if (e.key === "Escape" || e.key === "ArrowLeft" || e.key === "Tab") {
      e.preventDefault();
      close();
    }
  }

  return (
    <div
      ref={ref}
      class="menu"
      role="menu"
      style={{ visibility: "hidden" }}
      onKeyDown={onKey}
    >
      {heading && <div class="menu-head">{heading}</div>}
      {entries.map((m) => (
        <button
          key={m.label}
          type="button"
          role="menuitem"
          class={"menu-item" + (m.divided ? " divided" : "") + (m.checked ? " checked" : "") + (m.icon ? " with-icon" : "")}
          onClick={() => pick(m)}
        >{m.icon && <Icon name={m.icon} />}{m.label}</button>
      ))}
    </div>
  );
}

/** A menu that some button opened: which button, and what the menu holds. */
export interface OpenMenu {
  anchor: HTMLElement;
  back?: HTMLElement;
  heading?: string;
  entries: MenuEntry[];
}
