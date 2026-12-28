package player

import (
	"github.com/gopxl/beep/v2"
)

// Queue plays streamers sequentially, and otherwise outputs silence.
// It is not safe for concurrent use; Player guards it with speaker.Lock.
type Queue struct {
	streamers []beep.Streamer
}

// Add adds Streamers to the end of the queue.
func (q *Queue) Add(streamers ...beep.Streamer) {
	q.streamers = append(q.streamers, streamers...)
}

// Clear removes all Streamers from the queue.
func (q *Queue) Clear() {
	clear(q.streamers)
	q.streamers = q.streamers[:0]
}

// Stream streams the Streamer at the head of the queue, otherwise it streams silence.
func (q *Queue) Stream(samples [][2]float64) (n int, ok bool) {
	filled := 0
	for filled < len(samples) {
		// There are no streamers in the queue, so fill the rest with silence.
		if len(q.streamers) == 0 {
			clear(samples[filled:])
			break
		}

		// Stream from the first streamer in the queue. If it's drained, pop
		// it, continuing with the next streamer.
		n, ok := q.streamers[0].Stream(samples[filled:])
		if !ok {
			q.streamers[0] = nil
			q.streamers = q.streamers[1:]
		}
		filled += n
	}
	return len(samples), true
}

// Err returns no error.
func (q *Queue) Err() error {
	return nil
}
