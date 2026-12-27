package fingerprint

import (
	"math"
	"math/rand"
	"testing"
)

// noise is seconds of a rich, ever-changing spectrum, as music has; the same seed gives the same sound. (Pure
// tones would not do: their words are nearly all ones or all zeros, so any two agree.)
func noise(seed int64, seconds float64) []int16 {
	r := rand.New(rand.NewSource(seed))
	out := make([]int16, int(seconds*Rate))
	for i := range out {
		out[i] = int16(r.Intn(6000) - 3000)
	}
	return out
}

func join(parts ...[]int16) []int16 {
	var out []int16
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestLongestFindsTheSharedTune(t *testing.T) {
	theme := noise(1, 30)
	quiet := make([]int16, len(theme)) // the same tune, softer: words do not care for loudness
	for i, s := range theme {
		quiet[i] = s / 3
	}
	a := Of(join(noise(2, 20), theme, noise(3, 10)))
	b := Of(join(noise(4, 45), quiet, noise(5, 5)))
	s := Longest(a, b, int(10/Step))
	if s.Seconds() < 27 || s.Seconds() > 31 {
		t.Fatalf("stretch %.2fs, want about 30s", s.Seconds())
	}
	if at := float64(s.A) * Step; math.Abs(at-20) > 1 {
		t.Errorf("starts at %.2fs in a, want 20s", at)
	}
	if at := float64(s.B) * Step; math.Abs(at-45) > 1 {
		t.Errorf("starts at %.2fs in b, want 45s", at)
	}
}

func TestLongestFindsNothingInDifferentSound(t *testing.T) {
	a := Of(join(noise(6, 30), noise(7, 10)))
	b := Of(join(noise(8, 30), noise(9, 10)))
	if s := Longest(a, b, int(10/Step)); s.Len != 0 {
		t.Fatalf("found %.2fs at %d/%d in sounds that share nothing", s.Seconds(), s.A, s.B)
	}
}

func TestOfTooShort(t *testing.T) {
	if p := Of(make([]int16, frame)); p != nil {
		t.Fatalf("print of %d samples, want none", len(p))
	}
}
