package player

import (
	"math"
)

// crossfader plays a Queue, but instead of cutting off what's playing when
// the queue is replaced (which clicks), it fades the old sound out while the
// new one fades in.
//
// Sounds can't necessarily be played side by side: in AudioScrubber, the old and
// new sound read from the same decoder, and starting the new one seeks it. So
// cut renders the next fadeLen samples of the current output into a buffer,
// the "tail", before the queue is cleared, and plays that fading out.
//
// The tail is the whole current output, including any fade still in
// progress, so cuts in quick succession (hover mode moves every few
// milliseconds) still leave one tail. Fade-in and fade-out use complementary
// raised-cosine ramps that sum to 1, so the output never exceeds the louder
// of the two signals and can't clip, even when they're correlated
// (SineColor's sounds share an oscillator).
//
// Like Queue, it is not safe for concurrent use; Player guards it with
// speaker.Lock.
type crossfader struct {
	q       *Queue
	fadeLen int // Samples to fade over

	fadeInPos int          // Samples into the queue's fade-in; fadeLen when done
	tail      [][2]float64 // Captured output of the last cut, fading out
	tailPos   int          // Samples of tail played; len(tail) when done
}

func newCrossfader(q *Queue, fadeLen int) *crossfader {
	fadeLen = max(1, fadeLen)
	return &crossfader{q: q, fadeLen: fadeLen, fadeInPos: fadeLen}
}

// rampGain is the gain at sample pos of a fade-in over length samples: a
// raised cosine from 0 (at pos 0) to 1 (from pos length on). The matching
// fade-out has gain 1 - rampGain(pos, length).
func rampGain(pos, length int) float64 {
	if pos >= length {
		return 1
	}
	if pos <= 0 {
		return 0
	}
	return 0.5 - 0.5*math.Cos(math.Pi*float64(pos)/float64(length))
}

// fadeInGain is the crossfade's fade-in gain at sample pos; its fade-out
// gain is 1 - fadeInGain(pos).
func (x *crossfader) fadeInGain(pos int) float64 {
	return rampGain(pos, x.fadeLen)
}

// cut clears the queue, fading out whatever was playing, and fades in
// whatever is queued next. Call it instead of Queue.Clear, before sonifying
// the next sound.
func (x *crossfader) cut() {
	// Reuse the finished tail's buffer when there is one.
	next := x.tail
	if x.tailPos < len(x.tail) || len(next) != x.fadeLen {
		next = make([][2]float64, x.fadeLen)
	}
	x.render(next)
	x.q.Clear()
	x.tail, x.tailPos = next, 0
	x.fadeInPos = 0
}

// render writes the current output into samples, advancing the queue, its
// fade-in and the tail.
func (x *crossfader) render(samples [][2]float64) {
	x.q.Stream(samples)

	for i := 0; i < len(samples) && x.fadeInPos < x.fadeLen; i++ {
		g := x.fadeInGain(x.fadeInPos)
		samples[i][0] *= g
		samples[i][1] *= g
		x.fadeInPos++
	}

	for i := 0; i < len(samples) && x.tailPos < len(x.tail); i++ {
		g := 1 - x.fadeInGain(x.tailPos)
		samples[i][0] += g * x.tail[x.tailPos][0]
		samples[i][1] += g * x.tail[x.tailPos][1]
		x.tailPos++
	}
}

// Stream plays the queue, crossfading at each cut.
func (x *crossfader) Stream(samples [][2]float64) (n int, ok bool) {
	x.render(samples)
	return len(samples), true
}

// Err returns no error.
func (x *crossfader) Err() error {
	return nil
}
