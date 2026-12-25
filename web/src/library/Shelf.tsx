// A row that runs off the side of the page, as Jellyfin's: its heading, and buttons that scroll it by a page; the
// mouse wheel scrolls it too, and its scroll bar is hidden.
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { t } from "../shared/i18n";

const ARROW = (d: string) => <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true"><path fill="currentColor" d={d} /></svg>;

export function Shelf({ title, class: cls, children }: { title: string; class?: string; children: ComponentChildren }) {
  const row = useRef<HTMLUListElement>(null);
  const [ends, setEnds] = useState({ start: true, end: true });

  function measure() {
    const el = row.current;
    if (!el) return;
    setEnds({ start: el.scrollLeft <= 1, end: el.scrollLeft + el.clientWidth >= el.scrollWidth - 1 });
  }

  useEffect(() => {
    measure();
    const el = row.current;
    if (!el) return;
    const seen = new ResizeObserver(measure);
    seen.observe(el);
    // the wheel goes along the row while it can, then the page scrolls on
    function wheel(e: WheelEvent) {
      if (!el || Math.abs(e.deltaX) > Math.abs(e.deltaY) || el.scrollWidth <= el.clientWidth) return;
      const room = e.deltaY > 0 ? el.scrollWidth - el.clientWidth - el.scrollLeft : el.scrollLeft;
      if (room <= 1) return;
      e.preventDefault();
      el.scrollLeft += e.deltaMode === 1 ? e.deltaY * 40 : e.deltaY;
    }
    el.addEventListener("wheel", wheel, { passive: false });
    return () => {
      seen.disconnect();
      el.removeEventListener("wheel", wheel);
    };
  }, []);

  function page(dir: 1 | -1) {
    const el = row.current;
    if (el) el.scrollBy({ left: dir * el.clientWidth * 0.85, behavior: "smooth" });
  }

  return (
    <section class={"shelf" + (cls ? " " + cls : "")}>
      <div class="shelf-head">
        <h2>{title}</h2>
        {!(ends.start && ends.end) && (
          <span class="shelf-arrows">
            <button type="button" class="icon" tabIndex={-1} disabled={ends.start} aria-label={t("shelf.back")} title={t("shelf.back")}
              onClick={() => page(-1)}>{ARROW("M15.4 7.4 14 6l-6 6 6 6 1.4-1.4L10.8 12z")}</button>
            <button type="button" class="icon" tabIndex={-1} disabled={ends.end} aria-label={t("shelf.next")} title={t("shelf.next")}
              onClick={() => page(1)}>{ARROW("M8.6 16.6 10 18l6-6-6-6-1.4 1.4 4.6 4.6z")}</button>
          </span>
        )}
      </div>
      <ul class="shelf-row" ref={row} onScroll={measure}>{children}</ul>
    </section>
  );
}
