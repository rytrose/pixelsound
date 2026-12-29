package player

import (
	"image"
	"image/color"
	"testing"

	"github.com/gopxl/beep/v2"
	"github.com/rytrose/pixelsound/api"
)

// newTestPlayer returns a Player that isn't connected to the speaker, and a
// count of how many pixels it has sonified.
func newTestPlayer() (*Player, *int) {
	q := &Queue{}
	x := newCrossfader(q, testFadeLen)
	p := &Player{sr: 44100, q: q, x: x, c: &beep.Ctrl{Streamer: x}}
	sonified := 0
	p.SetImage(image.NewRGBA(image.Rect(0, 0, 4, 4)))
	p.SetPixelSound(&api.PixelSounder{
		T: func(prev image.Point, _ image.Rectangle) (image.Point, bool) { return prev, false },
		S: func(color.Color, beep.SampleRate, interface{}) (beep.Streamer, interface{}) {
			sonified++
			return beep.Take(100, constant(1)), nil
		},
	})
	return p, &sonified
}

func TestHoverDoesNotRetriggerSamePixel(t *testing.T) {
	p, sonified := newTestPlayer()
	a, b := image.Pt(1, 1), image.Pt(2, 1)

	steps := []struct {
		name      string
		point     image.Point
		retrigger bool
		want      bool
	}{
		{"first hover", a, false, true},
		{"same pixel", a, false, false},
		{"same pixel again", a, false, false},
		{"new pixel", b, false, true},
		{"back to the first", a, false, true},
		{"click the same pixel", a, true, true},
		{"move after the click", a, false, false},
	}
	wantSonified := 0
	for _, s := range steps {
		if got := p.Hover(s.point, s.retrigger); got != s.want {
			t.Errorf("%s: Hover(%v, %v) = %v, want %v", s.name, s.point, s.retrigger, got, s.want)
		}
		if s.want {
			wantSonified++
		}
		if *sonified != wantSonified {
			t.Fatalf("%s: sonified %d pixels, want %d", s.name, *sonified, wantSonified)
		}
	}
}

func TestHoverReplaysAfterPlaybackChanges(t *testing.T) {
	pt := image.Pt(1, 1)
	changes := map[string]func(p *Player){
		"Stop":          func(p *Player) { p.Stop() },
		"Play":          func(p *Player) { p.Play(image.Pt(0, 0)) },
		"PlayPixel":     func(p *Player) { p.PlayPixel(image.Pt(0, 0), false) },
		"SetImage":      func(p *Player) { p.SetImage(image.NewRGBA(image.Rect(0, 0, 4, 4))) },
		"SetPixelSound": func(p *Player) { p.SetPixelSound(p.ps) },
	}
	for name, change := range changes {
		p, _ := newTestPlayer()
		p.Hover(pt, false)
		change(p)
		if !p.Hover(pt, false) {
			t.Errorf("after %s, hovering the same pixel didn't play it", name)
		}
	}
}

func TestHoverIgnoresPointsOutsideImage(t *testing.T) {
	p, sonified := newTestPlayer()
	if p.Hover(image.Pt(4, 0), false) || p.Hover(image.Pt(-1, 2), true) {
		t.Error("Hover outside the image played something")
	}
	if *sonified != 0 {
		t.Errorf("sonified %d pixels, want 0", *sonified)
	}
}
