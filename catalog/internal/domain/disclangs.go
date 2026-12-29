package domain

// DiscLangs are the languages a user chose for one disc: its menus', its audio and its subtitles, as codes such as
// pt. Empty: the settings' (dvd_menu_language, dvd_audio_language, dvd_subtitle_language) apply. Subtitles
// SubtitlesOff: none.
type DiscLangs struct {
	Menu      string `json:"menu"`
	Audio     string `json:"audio"`
	Subtitles string `json:"subtitles"`
}

// SubtitlesOff is DiscLangs.Subtitles for a disc watched without subtitles.
const SubtitlesOff = "off"

// Check is an error if a language is not a code (or Subtitles not SubtitlesOff).
func (l DiscLangs) Check() *ValueError {
	if l.Menu != "" && !discLanguageRE.MatchString(l.Menu) {
		return badSetting("menu", "use a two-letter code such as pt")
	}
	if l.Audio != "" && !discLanguageRE.MatchString(l.Audio) {
		return badSetting("audio", "use a two-letter code such as pt")
	}
	if l.Subtitles != "" && l.Subtitles != SubtitlesOff && !discLanguageRE.MatchString(l.Subtitles) {
		return badSetting("subtitles", "use a two-letter code such as pt, or off")
	}
	return nil
}

// PlayerOptions are the options the player opens the disc with (see ports.PlayerState.Write). A language not
// chosen has none: the settings' applies, which the player starts with (see Settings.ForPlayer).
func (l DiscLangs) PlayerOptions() []string {
	var out []string
	if l.Menu != "" {
		out = append(out, "menu-language="+l.Menu)
	}
	if l.Audio != "" {
		out = append(out, "audio-language="+l.Audio)
	}
	switch l.Subtitles {
	case "":
	case SubtitlesOff:
		out = append(out, "sub-language=none")
	default:
		out = append(out, "sub-language="+l.Subtitles)
	}
	return out
}

// TrackLang is the language of the track VLC numbers id in a title of set: an audio track (audio true) or a
// subtitle track. VLC numbers a DVD's tracks after their streams in the video: audio 0xBD80 on for AC-3
// (0xBD88 DTS, 0xBDA0 LPCM) and 0xC0 on for MPEG, subtitles 0xBD20 on; a Blu-ray's as the disc does (PID). -1 is no
// subtitles (SubtitlesOff). ok is
// false when the disc does not say the track's language.
func (s DVDSet) TrackLang(audio bool, id int64) (lang string, ok bool) {
	if !audio && id < 0 {
		return SubtitlesOff, true
	}
	for _, a := range s.Audio {
		if audio && a.PID != 0 && a.PID == id {
			return a.Lang, a.Lang != ""
		}
	}
	for _, t := range s.Subtitles {
		if !audio && t.PID != 0 && t.PID == id {
			return t.Lang, t.Lang != ""
		}
	}
	n := -1
	switch {
	case audio && id >= 0xC0 && id < 0xC8:
		n = int(id - 0xC0)
	case audio && id >= 0xBD80 && id < 0xBD88:
		n = int(id - 0xBD80)
	case audio && id >= 0xBD88 && id < 0xBD90:
		n = int(id - 0xBD88)
	case audio && id >= 0xBDA0 && id < 0xBDA8:
		n = int(id - 0xBDA0)
	case !audio && id >= 0xBD20 && id < 0xBD40:
		n = int(id - 0xBD20)
	}
	switch {
	case n < 0:
	case audio && n < len(s.Audio):
		lang = s.Audio[n].Lang
	case !audio && n < len(s.Subtitles):
		lang = s.Subtitles[n].Lang
	}
	return lang, lang != ""
}
