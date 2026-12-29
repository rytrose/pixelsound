package player

import (
	"math"
	"testing"

	"github.com/gopxl/beep/v2"
)

const testRampLen = 32

// drain streams all of s in chunks of size chunk, returning channel 0.
func drain(t *testing.T, s beep.Streamer, chunk int) []float64 {
	t.Helper()
	var out []float64
	buf := make([][2]float64, chunk)
	for range 1_000_000 {
		n, ok := s.Stream(buf)
		for _, x := range buf[:n] {
			out = append(out, x[0])
		}
		if !ok {
			return out
		}
	}
	t.Fatal("streamer never ended")
	return nil
}

// soundOf is a sound of n samples at full amplitude.
func soundOf(n int) beep.Streamer {
	return beep.Take(n, constant(1))
}

func TestSmoothEdgesKeepsLength(t *testing.T) {
	for _, n := range []int{0, 1, 2, 5, testRampLen, 2*testRampLen - 1, 2 * testRampLen, 1000} {
		for _, chunk := range []int{1, 7, testRampLen, 512} {
			if got := len(drain(t, newSmoothEdges(soundOf(n), testRampLen), chunk)); got != n {
				t.Errorf("length %d, chunks of %d: got %d samples", n, chunk, got)
			}
		}
	}
}

func TestSmoothEdgesRampsBothEnds(t *testing.T) {
	const n = 1000
	for _, chunk := range []int{1, 7, testRampLen, 512} {
		out := drain(t, newSmoothEdges(soundOf(n), testRampLen), chunk)
		if out[0] != 0 || out[n-1] != 0 {
			t.Errorf("chunks of %d: first and last samples = %v, %v; want 0, 0", chunk, out[0], out[n-1])
		}
		// The steepest step of a raised cosine from 0 to 1 over L samples is
		// about pi/(2L).
		if j := maxJump(out); j > 1.1*math.Pi/(2*testRampLen) {
			t.Errorf("chunks of %d: largest step = %v, want <= %v", chunk, j, 1.1*math.Pi/(2*testRampLen))
		}
		for i := testRampLen; i < n-testRampLen; i++ {
			if out[i] != 1 {
				t.Fatalf("chunks of %d: sample %d = %v, want 1 (unchanged)", chunk, i, out[i])
			}
		}
	}
}

func TestSmoothEdgesShortSoundsStillRamp(t *testing.T) {
	for _, n := range []int{4, 10, testRampLen, 2*testRampLen - 1} {
		for _, chunk := range []int{1, 3, 512} {
			out := drain(t, newSmoothEdges(soundOf(n), testRampLen), chunk)
			ramp := n / 2
			if out[0] != 0 || out[n-1] != 0 {
				t.Errorf("length %d, chunks of %d: ends = %v, %v; want 0, 0", n, chunk, out[0], out[n-1])
			}
			if j := maxJump(out); j > 1.1*math.Pi/(2*float64(ramp)) {
				t.Errorf("length %d, chunks of %d: largest step = %v, want <= %v", n, chunk, j, 1.1*math.Pi/(2*float64(ramp)))
			}
			for i, s := range out {
				if s < 0 || s > 1 {
					t.Fatalf("length %d: sample %d = %v, want within [0, 1]", n, i, s)
				}
				// Both ramps must use the same, shortened length, even when
				// the fade-in plays before the end has been read.
				if math.Abs(s-out[n-1-i]) > 1e-12 {
					t.Fatalf("length %d, chunks of %d: sample %d = %v but its mirror %d = %v; ramps differ",
						n, chunk, i, s, n-1-i, out[n-1-i])
				}
			}
		}
	}
}

// Sounds played back to back in the queue (the traversal modes) each ramp,
// so the joins between them have no steps either.
func TestSmoothEdgesJoinsInQueue(t *testing.T) {
	q := &Queue{}
	for i := range 5 {
		q.Add(newSmoothEdges(beep.Take(100+37*i, constant(float64(1-2*(i%2)))), testRampLen))
	}
	out := play(newCrossfader(q, testFadeLen), 1000, 64)
	if j := maxJump(out); j > 1.1*math.Pi/(2*testRampLen) {
		t.Errorf("largest step = %v, want <= %v", j, 1.1*math.Pi/(2*testRampLen))
	}
}
