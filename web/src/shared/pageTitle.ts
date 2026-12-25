const APP_TITLE = document.title;

/** The browser tab's title (and a bookmark's name): what the page shows, then the app's name. */
export function pageTitle(name: string): void {
  document.title = name ? name + " · " + APP_TITLE : APP_TITLE;
}
