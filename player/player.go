// Package player plays a PixelSound for an image through the system speaker.
package player

import (
	"fmt"
	"image"
	"sync"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/effects"
	"github.com/gopxl/beep/v2/speaker"
	"github.com/rytrose/pixelsound/api"
)

// fadeDuration is how long a sound fades out, while the next fades in, when
// playback is cut short (hover mode does this on every move). Long enough to
// avoid clicks, short enough to still sound immediate.
const fadeDuration = 8 * time.Millisecond

// rampDuration is how long each pixel's sound ramps up from silence at its
// start and down to silence at its end, so sounds that start or stop on
// their own (not cut short) don't click either. Short, because in the
// traversal modes sounds play back to back and each ramp is a brief dip.
const rampDuration = 3 * time.Millisecond

// Player controls audio playback of a PixelSound.
//
// The queue, crossfade, control and volume streamers are read by the
// speaker's audio goroutine, so every mutation of them happens under
// speaker.Lock.
type Player struct {
	sr    beep.SampleRate // Sample rate of playback
	i     image.Image     // Image being played
	ps    api.PixelSound  // Algorithms for traversal and sonification
	loc   image.Point     // Pixel location
	state interface{}     // Previous state from sonification
	q     *Queue          // Streamer to queue up playback
	x     *crossfader     // Streamer to crossfade when the queue is cut
	c     *beep.Ctrl      // Streamer to play/pause
	v     *effects.Volume // Streamer to control volume

	pointMu     sync.Mutex
	latestPoint *image.Point // The latest played point
}

// NewPlayer initializes the speaker and creates a Player.
// The speaker may only be initialized once per process.
func NewPlayer(sampleRate beep.SampleRate, bufferSize int) (*Player, error) {
	if err := speaker.Init(sampleRate, bufferSize); err != nil {
		return nil, fmt.Errorf("initializing speaker: %w", err)
	}

	q := &Queue{}
	x := newCrossfader(q, sampleRate.N(fadeDuration))
	c := &beep.Ctrl{Streamer: x}
	v := &effects.Volume{Streamer: c, Base: 2}

	// Start playing (plays silence until something is queued)
	speaker.Play(v)

	return &Player{sr: sampleRate, q: q, x: x, c: c, v: v}, nil
}

// SampleRate returns the playback sample rate.
func (p *Player) SampleRate() beep.SampleRate { return p.sr }

// SetImage sets the current image, stopping playback.
func (p *Player) SetImage(im image.Image) {
	speaker.Lock()
	defer speaker.Unlock()
	p.x.cut()
	p.i = im
}

// SetPixelSound sets the current PixelSound, stopping playback.
func (p *Player) SetPixelSound(ps api.PixelSound) {
	speaker.Lock()
	defer speaker.Unlock()
	p.x.cut()
	p.ps = ps
	p.state = nil
}

// Ready reports whether both an image and a PixelSound are set.
func (p *Player) Ready() bool {
	speaker.Lock()
	defer speaker.Unlock()
	return p.i != nil && p.ps != nil
}

// Play traverses the image with the PixelSound starting from start, until the
// traversal finishes or playback is stopped.
func (p *Player) Play(start image.Point) {
	speaker.Lock()
	defer speaker.Unlock()
	if p.i == nil || p.ps == nil {
		return
	}
	p.x.cut()
	p.loc = start
	p.setLatestPoint(p.loc)
	p.q.Add(beep.Seq(p.sonify(), beep.Callback(p.next)))
}

// next runs on the audio goroutine (inside speaker.Lock) once the previous
// pixel finishes, and queues up the next pixel, if there is one.
func (p *Player) next() {
	if p.ps == nil || p.i == nil {
		return
	}
	var ok bool
	p.loc, ok = p.ps.Traverse(p.loc, p.i.Bounds())
	p.setLatestPoint(p.loc)
	if ok {
		p.q.Add(beep.Seq(p.sonify(), beep.Callback(p.next)))
	} else {
		p.q.Add(p.sonify())
	}
}

// PlayPixel plays the pixel at the provided point. If queue is false,
// anything currently playing is stopped first.
func (p *Player) PlayPixel(point image.Point, queue bool) {
	speaker.Lock()
	defer speaker.Unlock()
	if p.i == nil || p.ps == nil || !point.In(p.i.Bounds()) {
		return
	}
	if !queue {
		// Cut before sonifying: sonifying may seek a source that the
		// previous streamer is still reading from.
		p.x.cut()
	}
	p.loc = point
	p.setLatestPoint(p.loc)
	p.q.Add(p.sonify())
}

// sonify must be called with speaker.Lock held.
func (p *Player) sonify() beep.Streamer {
	s, state := p.ps.Sonify(p.i.At(p.loc.X, p.loc.Y), p.sr, p.state)
	p.state = state
	return newSmoothEdges(s, p.sr.N(rampDuration))
}

func (p *Player) setLatestPoint(pt image.Point) {
	p.pointMu.Lock()
	p.latestPoint = &pt
	p.pointMu.Unlock()
}

// LatestPoint returns the most recently played point, if any.
func (p *Player) LatestPoint() (image.Point, bool) {
	p.pointMu.Lock()
	defer p.pointMu.Unlock()
	if p.latestPoint == nil {
		return image.Point{}, false
	}
	return *p.latestPoint, true
}

// Stop clears the queue to stop playback.
func (p *Player) Stop() {
	speaker.Lock()
	p.x.cut()
	speaker.Unlock()
}

// SetPaused sets the playing/paused state of the player.
func (p *Player) SetPaused(paused bool) {
	speaker.Lock()
	p.c.Paused = paused
	speaker.Unlock()
}

// SetMuted sets the mute status of the player.
func (p *Player) SetMuted(muted bool) {
	speaker.Lock()
	p.v.Silent = muted
	speaker.Unlock()
}

// SetVolume sets the volume of the player, as a power of 2.
// 0 is no volume change, negative numbers are quieter, positive numbers are louder.
func (p *Player) SetVolume(v float64) {
	speaker.Lock()
	p.v.Volume = v
	speaker.Unlock()
}
