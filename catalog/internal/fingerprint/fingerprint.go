// Package fingerprint finds the same sound in two recordings: a series' opening in its episodes, or its end
// credits. A recording becomes a print, a 32-bit word every Step seconds that says how the energy of 33 bands of
// its spectrum changes, band to band and from one moment to the next (as Haitsma and Kalker's audio
// fingerprints, and Chromaprint, which Jellyfin's Intro Skipper uses). The same music gives nearly the same words,
// whatever its loudness; two prints are then compared at every shift for the longest stretch that agrees.
package fingerprint

import (
	"math"
	"math/bits"
	"math/cmplx"
)

// Rate is the samples a second the sound is given at: mono, 16 bits.
const Rate = 8000

const (
	frame = 2048 // samples a word looks at (256 ms)
	hop   = 1000 // samples from one word to the next
	bands = 33   // a word compares neighbouring bands: 32 bits
	lowHz = 300
	topHz = 3000
)

// Step is the seconds from one word of a print to the next.
const Step = float64(hop) / Rate

// Print is a recording's words, one every Step seconds.
type Print []uint32

// Of makes the print of sound at Rate samples a second.
func Of(pcm []int16) Print {
	if len(pcm) < frame+hop {
		return nil
	}
	window := make([]float64, frame)
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/(frame-1))
	}
	edges := make([]int, bands+1) // FFT bins where each band starts, log-spaced
	for b := range edges {
		hz := lowHz * math.Pow(float64(topHz)/lowHz, float64(b)/bands)
		edges[b] = int(hz * frame / Rate)
	}
	buf := make([]complex128, frame)
	var prev []float64
	var out Print
	for at := 0; at+frame <= len(pcm); at += hop {
		for i := range buf {
			buf[i] = complex(float64(pcm[at+i])*window[i], 0)
		}
		fft(buf)
		energy := make([]float64, bands)
		for b := 0; b < bands; b++ {
			for k := edges[b]; k < edges[b+1] || k == edges[b]; k++ {
				energy[b] += real(buf[k])*real(buf[k]) + imag(buf[k])*imag(buf[k])
			}
		}
		if prev != nil {
			var word uint32
			for m := 0; m < bands-1; m++ {
				if (energy[m]-energy[m+1])-(prev[m]-prev[m+1]) > 0 {
					word |= 1 << m
				}
			}
			out = append(out, word)
		}
		prev = energy
	}
	return out
}

// fft is an in-place radix-2 transform; len(x) is a power of two.
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := 0; k < size/2; k++ {
				a, b := x[start+k], x[start+k+size/2]*wk
				x[start+k], x[start+k+size/2] = a+b, a-b
				wk *= w
			}
		}
	}
}

const (
	maxErrors = 10 // bits two words may differ in and still agree
	maxGap    = 6  // words in a row that may disagree inside a stretch
)

// Stretch is where the same sound is in two prints: from word A to word A+Len in the first, B to B+Len in the
// second.
type Stretch struct{ A, B, Len int }

// Seconds is the stretch's length.
func (s Stretch) Seconds() float64 { return float64(s.Len) * Step }

// Longest finds the longest stretch the two prints share, at any shift of one against the other; Len 0 when they
// share none of at least min words.
func Longest(a, b Print, min int) Stretch {
	var best Stretch
	for shift := -(len(b) - 1); shift < len(a); shift++ {
		// word i of a against word i-shift of b
		from, to := max(0, shift), min2(len(a), len(b)+shift)
		if to-from < min || to-from <= best.Len {
			continue
		}
		start, last, agree := -1, -1, 0
		closeRun := func() {
			if start >= 0 {
				n := last - start + 1
				if n >= min && n > best.Len && agree*2 >= n {
					best = Stretch{A: start, B: start - shift, Len: n}
				}
			}
			start, agree = -1, 0
		}
		for i := from; i < to; i++ {
			if bits.OnesCount32(a[i]^b[i-shift]) > maxErrors {
				if start >= 0 && i-last > maxGap {
					closeRun()
				}
				continue
			}
			if start < 0 {
				start = i
			}
			last = i
			agree++
		}
		closeRun()
	}
	return best
}

func min2(a, b int) int {
	if a < b {
		return a
	}
	return b
}
