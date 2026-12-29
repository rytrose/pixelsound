//go:build js && wasm

// Command wasm is the browser build of pixelsound. It exposes a JavaScript API
// on globalThis.pixelsound; see the README for the API reference.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sync"
	"syscall/js"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/rytrose/pixelsound/api"
	"github.com/rytrose/pixelsound/player"
	"github.com/rytrose/pixelsound/sonification"
	"github.com/rytrose/pixelsound/traversal"
	"github.com/rytrose/pixelsound/util"
	_ "golang.org/x/image/webp"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const (
	sampleRate = beep.SampleRate(44100)
	bufferSize = 2048
)

// app holds the state behind the JS API. Fields are guarded by mu; the player
// does its own locking.
type app struct {
	mu       sync.Mutex
	initOnce sync.Once
	initErr  error
	player   *player.Player
	im       image.Image
	scrubber *sonification.AudioScrubber
	scrub    float64 // Last audio position played, as a fraction; -1 if none
	ps       api.PixelSound
}

func main() {
	a := &app{scrub: -1}
	js.Global().Set("pixelsound", wrapAPI(map[string]any{
		"version":      version,
		"init":         asyncFunc(a.init),
		"setImage":     asyncFunc(a.setImage),
		"setAudio":     asyncFunc(a.setAudio),
		"useSineColor": syncFunc(a.useSineColor),
		"playAt":       syncFunc(a.playAt),
		"traverseFrom": syncFunc(a.traverseFrom),
		"stop":         syncFunc(a.stop),
		"setPaused":    syncFunc(a.setPaused),
		"setMuted":     syncFunc(a.setMuted),
		"setVolume":    syncFunc(a.setVolume),
		"getState":     syncFunc(a.getState),
	}))

	if d := js.Global().Get("dispatchEvent"); d.Type() == js.TypeFunction {
		js.Global().Call("dispatchEvent", js.Global().Get("Event").New("pixelsoundready"))
	}

	// The JS API only works while the Go program is running.
	select {}
}

// init initializes audio output. Browsers only start audio after a user
// gesture, so call it from a click handler. Safe to call more than once.
func (a *app) init(args []js.Value) (func() (any, error), error) {
	return func() (any, error) {
		a.initOnce.Do(func() {
			done := make(chan struct{})
			go nudgeAudioResume(done)
			p, err := player.NewPlayer(sampleRate, bufferSize)
			close(done)
			a.mu.Lock()
			a.player, a.initErr = p, err
			a.mu.Unlock()
		})
		return nil, a.initErr
	}, nil
}

// nudgeAudioResume works around how oto starts audio in the browser: after
// creating its AudioContext, it waits for the *next* mouseup, keyup or
// touchend on document before resuming it. When init() is called from a
// click handler, that click's mouseup has already fired, so oto would wait
// for a second click. Browsers allow resuming audio for a few seconds after a
// gesture ("transient activation"), so a synthetic keyup sent now resumes it.
// Without a recent gesture the resume stays pending, and oto resumes on the
// user's next real interaction instead.
func nudgeAudioResume(done <-chan struct{}) {
	doc := js.Global().Get("document")
	if doc.Type() != js.TypeObject {
		return
	}
	for range 20 {
		select {
		case <-done:
			return
		case <-time.After(50 * time.Millisecond):
		}
		doc.Call("dispatchEvent", js.Global().Get("Event").New("keyup"))
	}
}

// setImage(bytes: Uint8Array) => Promise<{width, height}>
func (a *app) setImage(args []js.Value) (func() (any, error), error) {
	data, err := bytesArg(args, 0)
	if err != nil {
		return nil, err
	}
	return func() (any, error) {
		im, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("decoding image: %w", err)
		}
		p, err := a.requirePlayer()
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.im = im
		a.mu.Unlock()
		p.SetImage(im)
		b := im.Bounds()
		return map[string]any{"width": b.Dx(), "height": b.Dy()}, nil
	}, nil
}

// setAudio(bytes: Uint8Array) => Promise<{samples, sampleRate, duration}>
// Accepts MP3, WAV, Ogg Vorbis or FLAC, and switches to audio scrubbing.
func (a *app) setAudio(args []js.Value) (func() (any, error), error) {
	data, err := bytesArg(args, 0)
	if err != nil {
		return nil, err
	}
	return func() (any, error) {
		s, err := sonification.NewAudioScrubber(data)
		if err != nil {
			return nil, err
		}
		p, err := a.requirePlayer()
		if err != nil {
			return nil, err
		}
		ps := &api.PixelSounder{T: traversal.Random, S: s.SonifyFunc(a.setScrub)}
		p.SetPixelSound(ps)

		a.mu.Lock()
		old := a.scrubber
		a.scrubber, a.ps, a.scrub = s, ps, -1
		a.mu.Unlock()
		if old != nil {
			old.Close()
		}

		sr := s.Format().SampleRate
		return map[string]any{
			"samples":    s.Len(),
			"sampleRate": int(sr),
			"duration":   sr.D(s.Len()).Seconds(),
		}, nil
	}, nil
}

// useSineColor() switches to a sine wave whose pitch follows red and whose
// duration follows green. Needs no audio file.
func (a *app) useSineColor(args []js.Value) (any, error) {
	p, err := a.requirePlayer()
	if err != nil {
		return nil, err
	}
	ps := &api.PixelSounder{T: traversal.Random, S: sonification.NewSineColor(sampleRate)}
	p.SetPixelSound(ps)
	a.mu.Lock()
	a.ps, a.scrub = ps, -1
	a.mu.Unlock()
	return nil, nil
}

// playAt(x, y, retrigger = false) plays the single pixel at fractional
// coordinates (0-1) of the image, stopping anything playing. Moving within
// the pixel already playing doesn't restart it, unless retrigger is true.
// Returns whether a pixel was played.
func (a *app) playAt(args []js.Value) (any, error) {
	p, pt, ok, err := a.pointArg(args)
	if err != nil || !ok {
		return false, err
	}
	return p.Hover(pt, boolArg(args, 2)), nil
}

// traverseFrom(x, y, traversal = "random") plays continuously from fractional
// coordinates, following a traversal: "random" or "scan". Returns whether
// playback started.
func (a *app) traverseFrom(args []js.Value) (any, error) {
	p, pt, ok, err := a.pointArg(args)
	if err != nil || !ok {
		return false, err
	}
	name := "random"
	if len(args) > 2 && args[2].Type() == js.TypeString {
		name = args[2].String()
	}
	var t api.TraverseFunc
	switch name {
	case "random":
		t = traversal.Random
	case "scan":
		t = traversal.TtoBLtoR
	default:
		return nil, fmt.Errorf("unknown traversal %q: expected \"random\" or \"scan\"", name)
	}
	a.mu.Lock()
	ps := a.ps
	a.mu.Unlock()
	p.SetPixelSound(&api.PixelSounder{T: t, S: ps.Sonify})
	p.Play(pt)
	return true, nil
}

func (a *app) stop(args []js.Value) (any, error) {
	p, err := a.requirePlayer()
	if err == nil {
		p.Stop()
	}
	return nil, err
}

func (a *app) setPaused(args []js.Value) (any, error) {
	p, err := a.requirePlayer()
	if err == nil {
		p.SetPaused(boolArg(args, 0))
	}
	return nil, err
}

func (a *app) setMuted(args []js.Value) (any, error) {
	p, err := a.requirePlayer()
	if err == nil {
		p.SetMuted(boolArg(args, 0))
	}
	return nil, err
}

// setVolume(v) sets volume as a power of 2: 0 is unchanged, -1 is half.
func (a *app) setVolume(args []js.Value) (any, error) {
	v, err := numberArg(args, 0)
	if err != nil {
		return nil, err
	}
	p, err := a.requirePlayer()
	if err == nil {
		p.SetVolume(v)
	}
	return nil, err
}

// getState() returns what is playing, for drawing each animation frame:
// { point: {x, y, fx, fy, color: [r, g, b]} | null, scrub: number | null }
// x/y are image pixels; fx/fy are fractions of the image size.
func (a *app) getState(args []js.Value) (any, error) {
	a.mu.Lock()
	p, im, scrub := a.player, a.im, a.scrub
	a.mu.Unlock()

	state := map[string]any{"point": nil, "scrub": nil}
	if scrub >= 0 {
		state["scrub"] = scrub
	}
	if p == nil || im == nil {
		return state, nil
	}
	if pt, ok := p.LatestPoint(); ok && pt.In(im.Bounds()) {
		b := im.Bounds()
		r, g, bl, _ := util.Uint8RGBA(im.At(pt.X, pt.Y))
		state["point"] = map[string]any{
			"x":     pt.X - b.Min.X,
			"y":     pt.Y - b.Min.Y,
			"fx":    (float64(pt.X-b.Min.X) + 0.5) / float64(b.Dx()),
			"fy":    (float64(pt.Y-b.Min.Y) + 0.5) / float64(b.Dy()),
			"color": []any{int(r), int(g), int(bl)},
		}
	}
	return state, nil
}

// setScrub runs on the audio goroutine, so it only records the position.
func (a *app) setScrub(position float64) {
	a.mu.Lock()
	a.scrub = position
	a.mu.Unlock()
}

func (a *app) requirePlayer() (*player.Player, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.player == nil {
		return nil, errors.New("pixelsound is not initialized: call and await pixelsound.init() first")
	}
	return a.player, nil
}

// pointArg reads fractional (x, y) arguments as an image point. ok is false,
// with no error, when there is nothing to play yet.
func (a *app) pointArg(args []js.Value) (*player.Player, image.Point, bool, error) {
	fx, err := numberArg(args, 0)
	if err != nil {
		return nil, image.Point{}, false, err
	}
	fy, err := numberArg(args, 1)
	if err != nil {
		return nil, image.Point{}, false, err
	}
	p, err := a.requirePlayer()
	if err != nil {
		return nil, image.Point{}, false, err
	}
	a.mu.Lock()
	im, ps := a.im, a.ps
	a.mu.Unlock()
	if im == nil || ps == nil {
		return p, image.Point{}, false, nil
	}
	b := im.Bounds()
	return p, image.Point{
		X: b.Min.X + clampIndex(fx, b.Dx()),
		Y: b.Min.Y + clampIndex(fy, b.Dy()),
	}, true, nil
}

func clampIndex(f float64, n int) int {
	i := int(math.Floor(f * float64(n)))
	return max(0, min(n-1, i))
}
