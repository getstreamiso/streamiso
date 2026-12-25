// Where the player goes back to: the page a disc was opened from (a disc's page, a tab, a search), kept for this
// browser tab. The plain address (the tab chosen last) when there is none.
const RETURN = "streamisoReturn";

/** Keeps the address shown now as the one to come back to from the player. */
export function returnHere(): void {
  try {
    sessionStorage.setItem(RETURN, window.location.pathname + window.location.search);
  } catch {
    /* no sessionStorage: the plain address */
  }
}

/** The address to come back to from the player: one of the library's own, never another site. */
export function returnAddress(): string {
  try {
    const to = sessionStorage.getItem(RETURN) || "/";
    return /^\/(?!\/)/.test(to) ? to : "/";
  } catch {
    return "/";
  }
}
