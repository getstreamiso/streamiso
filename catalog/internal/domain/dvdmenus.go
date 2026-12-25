package domain

// A disc's menus. A DVD's menu button opens its main menu (the player's "menu-title"): the other menus its IFO
// files list (Root, Chapters, Audio, Subtitles, Angle) are programs of the disc that may jump anywhere, so they are
// not offered.

// MenuTitle is the id of a disc's main menu in the API.
const MenuTitle = "title"

// A Blu-ray's menus are drawn by the disc's own program, which the player reaches by two keys only: its main
// menu (Top menu, as a DVD's Title menu) and its pop-up menu over the film. Both work during the film.
const MenuPopup = "popup"

var BlurayMenus = []string{MenuTitle, MenuPopup}

// DVDLayout is what a DVD's IFO files say about its titles and menus.
type DVDLayout struct {
	// MenuLanguages are the languages the disc has its menus in (codes such as "pt"), in its order
	MenuLanguages []string
	TitleSets     []int          // the title set of each title, from title 1
	Titles        []DVDTitle     // each title, from title 1 (see dvdinfo.go)
	Sets          map[int]DVDSet // each title set's picture, sound and subtitles
	// MenusRead: the commands of the menus and their buttons were read, so a title that none of them opens is one
	// (see DVDTitle.Refs, Egg)
	MenusRead bool
}
