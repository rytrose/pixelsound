package sonification

import (
	"bytes"
	"errors"
	"fmt"
	"image/color"
	"io"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/flac"
	"github.com/gopxl/beep/v2/mp3"
	"github.com/gopxl/beep/v2/vorbis"
	"github.com/gopxl/beep/v2/wav"
	"github.com/rytrose/pixelsound/api"
	"github.com/rytrose/pixelsound/log"
	"github.com/rytrose/pixelsound/util"
)

// resampleQuality determines the quality when resampling.
const resampleQuality = 3

// ErrUnsupportedAudio is returned for audio that is not MP3, WAV, Ogg Vorbis or FLAC.
var ErrUnsupportedAudio = errors.New("unsupported audio format: expected MP3, WAV, Ogg Vorbis or FLAC")

// AudioScrubber sonifies pixels by playing a slice of an audio file.
type AudioScrubber struct {
	streamer beep.StreamSeekCloser
	format   beep.Format
}

// NewAudioScrubber decodes an audio file, sniffing its format from its contents.
func NewAudioScrubber(data []byte) (*AudioScrubber, error) {
	// The decoders need an io.Seeker to scrub, so don't use io.NopCloser,
	// which hides the Seek method.
	r := readSeekNopCloser{bytes.NewReader(data)}
	var (
		s      beep.StreamSeekCloser
		format beep.Format
		err    error
	)
	switch sniffAudio(data) {
	case "mp3":
		s, format, err = mp3.Decode(r)
	case "wav":
		s, format, err = wav.Decode(r)
	case "ogg":
		s, format, err = vorbis.Decode(r)
	case "flac":
		s, format, err = flac.Decode(r)
	default:
		return nil, ErrUnsupportedAudio
	}
	if err != nil {
		return nil, fmt.Errorf("decoding audio: %w", err)
	}
	if s.Len() == 0 {
		return nil, errors.New("audio file contains no samples")
	}
	return &AudioScrubber{streamer: s, format: format}, nil
}

// Len returns the number of samples in the audio.
func (a *AudioScrubber) Len() int { return a.streamer.Len() }

// Format returns the audio's format.
func (a *AudioScrubber) Format() beep.Format { return a.format }

// Close releases the decoder.
func (a *AudioScrubber) Close() error { return a.streamer.Close() }

// SonifyFunc returns a SonifyFunc that uses RGB to determine playback
// location (R), duration (G) and speed (B). onScrub, if non-nil, is called
// with the start position as a fraction (0-1) of the audio's length.
func (a *AudioScrubber) SonifyFunc(onScrub func(position float64)) api.SonifyFunc {
	return func(c color.Color, sr beep.SampleRate, state interface{}) (beep.Streamer, interface{}) {
		r, g, b, _ := util.FloatRGBA(c)
		bufferLen := a.streamer.Len()

		// G - duration
		const maxDurFraction = 0.1
		const maxLenSeconds = 1
		maxSamples := maxLenSeconds * float64(sr)
		var durSamples int
		// If maxDurFraction of the audio is > maxLenSeconds, then set duration to the proportion of maxLenSeconds 
		if ((maxDurFraction * float64(bufferLen)) > maxSamples) {
			durSamples = int(g * maxSamples)
		} else {
			durSamples = int(maxDurFraction * g * float64(bufferLen))
		}

		// R - location
		startSample := int(r * float64(bufferLen-durSamples))
		if err := a.streamer.Seek(startSample); err != nil {
			log.Println("unable to seek audio:", err)
			return beep.Silence(0), state
		}
		s := beep.Take(durSamples, a.streamer)

		// B - speed (resampling ratio)
		var speed float64
		if b < 0.5 {
			speed = 1 + (2.0 * b) // Speed up when less blue
		} else {
			speed = 0.5 + (1 - b) // Slow down when more blue
		}
		// Also convert from the file's sample rate to the playback sample rate.
		ratio := speed * float64(a.format.SampleRate) / float64(sr)

		if onScrub != nil {
			onScrub(float64(startSample) / float64(bufferLen))
		}
		return beep.ResampleRatio(resampleQuality, ratio, s), state
	}
}

type readSeekNopCloser struct{ io.ReadSeeker }

func (readSeekNopCloser) Close() error { return nil }

// sniffAudio identifies an audio format from its leading bytes.
func sniffAudio(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("ID3")),
		len(data) > 1 && data[0] == 0xFF && data[1]&0xE0 == 0xE0: // MPEG frame sync
		return "mp3"
	case len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE")):
		return "wav"
	case bytes.HasPrefix(data, []byte("OggS")):
		return "ogg"
	case bytes.HasPrefix(data, []byte("fLaC")):
		return "flac"
	}
	return ""
}
