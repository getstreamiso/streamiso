// A season's discs open on the page, right after its card: the cards after it slide to where they go to make room,
// and its discs come out of its card (and go back into it when it closes). The usual FLIP way: where each card was
// before the change, then each starts from there after it.

/** Where each card of the grid is, by its section and what it shows. */
export type Places = Map<string, DOMRect>;

const EASE = "cubic-bezier(.2, .75, .25, 1)";

function still(): boolean {
  return !!window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

function items(root: HTMLElement): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(".item"));
}

function keyOf(el: HTMLElement): string {
  const section = el.closest("section")?.getAttribute("data-section") || "";
  if (el.dataset.group) return section + "|g:" + el.dataset.group;
  return section + "|" + (el.dataset.inGroup ? "in:" : "d:") + el.dataset.id;
}

function groupCard(root: HTMLElement, key: string): HTMLElement | null {
  return root.querySelector<HTMLElement>('.item[data-group="' + key.replace(/["\\]/g, "\\$&") + '"]');
}

/** Where the cards are now, before a season opens or closes. */
export function places(root: HTMLElement | null): Places {
  const out: Places = new Map();
  if (root) for (const el of items(root)) out.set(keyOf(el), el.getBoundingClientRect());
  return out;
}

/** Right after the change: each card slides from where it was, and the discs of the season that opened (group)
 * come out of its card, one after another. */
export function settle(root: HTMLElement | null, before: Places, group: string | null): void {
  if (!root || !before.size || still()) return;
  const from = group ? groupCard(root, group)?.getBoundingClientRect() : undefined;
  let n = 0;
  for (const el of items(root)) {
    if (!el.animate) return;
    const now = el.getBoundingClientRect();
    const was = before.get(keyOf(el));
    if (was) {
      const dx = was.left - now.left;
      const dy = was.top - now.top;
      if (Math.abs(dx) < 1 && Math.abs(dy) < 1) continue;
      el.animate([{ transform: `translate(${dx}px, ${dy}px)` }, { transform: "none" }], { duration: 380, easing: EASE });
    } else if (from && el.dataset.inGroup === group) {
      const dx = from.left - now.left;
      const dy = from.top - now.top;
      el.animate(
        [{ transform: `translate(${dx}px, ${dy}px) scale(.72)`, opacity: 0 }, { transform: "none", opacity: 1 }],
        { duration: 420, delay: n++ * 45, easing: EASE, fill: "backwards" },
      );
    }
  }
}

/** Before a season closes: its discs go back into its card. Done when they are there. */
export function fold(root: HTMLElement | null, group: string): Promise<void> {
  const to = root ? groupCard(root, group)?.getBoundingClientRect() : undefined;
  if (!root || !to || still()) return Promise.resolve();
  const discs = items(root).filter((el) => el.dataset.inGroup === group);
  const moves = discs.map((el, i) => {
    if (!el.animate) return Promise.resolve();
    const now = el.getBoundingClientRect();
    return el.animate(
      [{ transform: "none", opacity: 1 }, { transform: `translate(${to.left - now.left}px, ${to.top - now.top}px) scale(.72)`, opacity: 0 }],
      { duration: 220, delay: (discs.length - 1 - i) * 25, easing: "ease-in", fill: "forwards" },
    ).finished.then(() => undefined, () => undefined);
  });
  return Promise.all(moves).then(() => undefined);
}
