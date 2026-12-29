package player

import (
	"math"
	"testing"
)

// constant streams the same sample forever.
type constant float64

func (c constant) Stream(samples [][2]float64) (int, bool) {
	for i := range samples {
		samples[i] = [2]float64{float64(c), float64(c)}
	}
	return len(samples), true
}

func (constant) Err() error { return nil }

const testFadeLen = 64

// play streams n samples from x in chunks of size chunk, returning channel 0.
func play(x *crossfader, n, chunk int) []float64 {
	out := make([]float64, 0, n)
	buf := make([][2]float64, chunk)
	for len(out) < n {
		b := buf[:min(chunk, n-len(out))]
		x.Stream(b)
		for _, s := range b {
			out = append(out, s[0])
		}
	}
	return out
}

func maxJump(samples []float64) float64 {
	jump := 0.0
	for i := 1; i < len(samples); i++ {
		jump = max(jump, math.Abs(samples[i]-samples[i-1]))
	}
	return jump
}

func TestCrossfaderPassesThroughWithoutCuts(t *testing.T) {
	q := &Queue{}
	q.Add(constant(0.5))
	x := newCrossfader(q, testFadeLen)
	for i, s := range play(x, 500, 37) {
		if s != 0.5 {
			t.Fatalf("sample %d = %v, want 0.5", i, s)
		}
	}
}

func TestCrossfaderCutIsSmooth(t *testing.T) {
	q := &Queue{}
	q.Add(constant(1))
	x := newCrossfader(q, testFadeLen)
	before := play(x, 100, 100)

	x.cut()
	q.Add(constant(-1))
	after := play(x, 3*testFadeLen, 17)

	out := append(before, after...)
	// A hard cut would jump by 2. A raised-cosine fade of 2 over fadeLen
	// samples has a steepest step of about pi/fadeLen.
	if j := maxJump(out); j > 1.1*math.Pi/testFadeLen {
		t.Errorf("largest step = %v, want <= %v", j, 1.1*math.Pi/testFadeLen)
	}
	if after[0] != 1 {
		t.Errorf("first sample after cut = %v, want the old sound (1)", after[0])
	}
	for i, s := range after[testFadeLen:] {
		if s != -1 {
			t.Fatalf("sample %d after the fade = %v, want the new sound (-1)", testFadeLen+i, s)
		}
	}
}

func TestCrossfaderFromSilenceFadesIn(t *testing.T) {
	q := &Queue{}
	x := newCrossfader(q, testFadeLen)
	play(x, 10, 10)

	x.cut()
	q.Add(constant(1))
	out := play(x, 2*testFadeLen, 13)
	if out[0] != 0 {
		t.Errorf("first sample = %v, want 0", out[0])
	}
	if j := maxJump(out); j > 1.1*math.Pi/(2*testFadeLen) {
		t.Errorf("largest step = %v, want <= %v", j, 1.1*math.Pi/(2*testFadeLen))
	}
}

func TestCrossfaderStopFadesOut(t *testing.T) {
	q := &Queue{}
	q.Add(constant(1))
	x := newCrossfader(q, testFadeLen)
	play(x, 10, 10)

	x.cut() // Stop: nothing new is queued
	out := play(x, 2*testFadeLen, 29)
	if out[0] != 1 {
		t.Errorf("first sample = %v, want 1", out[0])
	}
	for i, s := range out[testFadeLen:] {
		if s != 0 {
			t.Fatalf("sample %d after the fade = %v, want silence", testFadeLen+i, s)
		}
	}
}

// Hover mode cuts every few milliseconds, often mid-fade. The gains of
// everything audible must still sum to 1: never louder than the sources.
func TestCrossfaderRapidCutsStayBounded(t *testing.T) {
	for _, every := range []int{1, 3, 10, testFadeLen / 2, testFadeLen - 1} {
		q := &Queue{}
		q.Add(constant(1))
		x := newCrossfader(q, testFadeLen)
		play(x, 5, 5)

		var out []float64
		for i := 0; i < 40; i++ {
			x.cut()
			q.Add(constant(1)) // Same level: any gain error shows directly
			out = append(out, play(x, every, 7)...)
		}
		for i, s := range out {
			if math.Abs(s-1) > 1e-9 {
				t.Fatalf("cut every %d samples: sample %d = %v, want 1", every, i, s)
			}
		}

		// Alternating signs must stay within [-1, 1].
		x = newCrossfader(q, testFadeLen)
		out = out[:0]
		for i := 0; i < 40; i++ {
			x.cut()
			q.Add(constant(float64(1 - 2*(i%2))))
			out = append(out, play(x, every, 7)...)
		}
		for i, s := range out {
			if math.Abs(s) > 1+1e-9 {
				t.Fatalf("cut every %d samples, alternating: sample %d = %v, want within [-1, 1]", every, i, s)
			}
		}
	}
}
