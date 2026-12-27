package domain

// The most a user or a device asks to receive: the picture's height and the bit rate. "" leaves the settings'
// own (Settings > Video quality); a limit only ever lowers them.
const (
	QualityAuto = ""
	Quality1080 = "1080"
	Quality720  = "720"
	Quality480  = "480"
	Quality360  = "360"
)

// Qualities are the choices, best first.
var Qualities = []string{QualityAuto, Quality1080, Quality720, Quality480, Quality360}

// QualityLimit is the tallest picture (lines) and the highest bit rate (kbit/s) a quality allows; 0, 0 for
// QualityAuto.
func QualityLimit(q string) (height, kbps int) {
	switch q {
	case Quality1080:
		return 1080, 8000
	case Quality720:
		return 720, 4000
	case Quality480:
		return 480, 2000
	case Quality360:
		return 360, 1000
	}
	return 0, 0
}

// CheckQuality refuses a quality that is not one of the choices.
func CheckQuality(q string) error {
	for _, ok := range Qualities {
		if q == ok {
			return nil
		}
	}
	return &ValueError{Code: "bad_quality", Msg: "No such quality"}
}

// EffectiveQuality is the quality a disc opened from this device plays at: the device's own, else its user's.
func EffectiveQuality(u *User, ss *Session) string {
	if ss != nil && ss.Quality != "" {
		return ss.Quality
	}
	if u != nil {
		return u.Quality
	}
	return QualityAuto
}

// FitHeight scales a picture of width x height down to at most maxHeight lines (0: as it is), keeping its shape
// and even sizes, as the encoder wants.
func FitHeight(width, height, maxHeight int) (int, int) {
	if maxHeight <= 0 || height <= maxHeight {
		return width, height
	}
	w := width * maxHeight / height
	return w &^ 1, maxHeight &^ 1
}
