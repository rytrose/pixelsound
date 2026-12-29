package player

import (
	"github.com/gopxl/beep/v2"
)

// smoothEdges wraps one pixel's sound, ramping its start up from silence and
// its end down to silence, so it doesn't click when it starts or stops at
// full amplitude.
//
// A sound's length isn't generally known up front (AudioScrubber's slices
// change length when resampled), so smoothEdges reads ahead of what it
// outputs by rampLen samples. When the sound ends, its last samples are
// already buffered and can be ramped down. Samples are still produced on
// demand; reading ahead adds no delay.
//
// A sound shorter than both ramps together gets ramps of half its length.
type smoothEdges struct {
	s       beep.Streamer
	rampLen int

	ahead [][2]float64 // Samples read from s and not yet output
	pos   int          // Samples output so far
	done  bool         // Whether s has ended
	total int          // Length of the sound, once done
}

func newSmoothEdges(s beep.Streamer, rampLen int) *smoothEdges {
	return &smoothEdges{s: s, rampLen: max(1, rampLen)}
}

// fill reads from s until want samples are buffered, or s ends.
func (e *smoothEdges) fill(want int) {
	for !e.done && len(e.ahead) < want {
		start := len(e.ahead)
		e.ahead = append(e.ahead, make([][2]float64, want-start)...)
		n, ok := e.s.Stream(e.ahead[start:])
		e.ahead = e.ahead[:start+n]
		// A streamer that returns nothing without ending would loop forever;
		// treat it as ended.
		if !ok || n == 0 {
			e.done = true
			e.total = e.pos + len(e.ahead)
		}
	}
}

// Stream outputs the sound with its ends ramped.
func (e *smoothEdges) Stream(samples [][2]float64) (n int, ok bool) {
	// Buffer rampLen past this chunk, so the end is seen in time to ramp it
	// down. Also buffer at least two ramps from the start, so a short sound's
	// length is known before its fade-in is played.
	e.fill(max(len(samples)+e.rampLen, 2*e.rampLen-e.pos))

	n = min(len(samples), len(e.ahead))
	if n == 0 {
		return 0, !e.done
	}

	ramp := e.rampLen
	if e.done && e.total < 2*ramp {
		ramp = max(1, e.total/2)
	}
	for i := range n {
		at := e.pos + i
		g := rampGain(at, ramp)
		if e.done {
			g *= rampGain(e.total-1-at, ramp)
		}
		samples[i][0] = g * e.ahead[i][0]
		samples[i][1] = g * e.ahead[i][1]
	}

	e.ahead = append(e.ahead[:0], e.ahead[n:]...)
	e.pos += n
	return n, true
}

// Err returns the wrapped sound's error.
func (e *smoothEdges) Err() error {
	return e.s.Err()
}
