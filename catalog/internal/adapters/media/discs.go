package media

import "streamiso/internal/domain"

type layouts interface {
	Layout(path string) (*domain.DVDLayout, error)
}

type sounds interface {
	Sound(path string, spans [][2]int64, seconds float64, rate int) ([]int16, error)
}

type stills interface {
	Frame(path string, from, to int64) ([]byte, error)
}

// Discs reads DVD and Blu-ray images alike: each layout, still and sound goes to the reader of the image's kind. It
// implements ports.DVDMenus, ports.Frames and ports.Sound.
type Discs struct {
	DVD          layouts
	DVDStills    stills
	DVDSound     sounds
	Bluray       layouts
	BlurayStills stills
	BluraySound  sounds
	IsBluray     func(path string) bool
}

func (d *Discs) Layout(path string) (*domain.DVDLayout, error) {
	if d.IsBluray(path) {
		return d.Bluray.Layout(path)
	}
	return d.DVD.Layout(path)
}

func (d *Discs) Frame(path string, from, to int64) ([]byte, error) {
	if d.IsBluray(path) {
		return d.BlurayStills.Frame(path, from, to)
	}
	return d.DVDStills.Frame(path, from, to)
}

func (d *Discs) Sound(path string, spans [][2]int64, seconds float64, rate int) ([]int16, error) {
	if d.IsBluray(path) {
		return d.BluraySound.Sound(path, spans, seconds, rate)
	}
	return d.DVDSound.Sound(path, spans, seconds, rate)
}

// IsBluray tells a Blu-ray image from a DVD's by its volume (UDF 2.x).
func IsBluray(path string) bool {
	bluray, _ := udfVolume(path)
	return bluray
}
