package traversal

import (
	"image"
)

// TtoBLtoR traverses an image left-to-right, then top-to-bottom.
// Returns false once the bottom-right pixel is reached.
func TtoBLtoR(prev image.Point, bounds image.Rectangle) (image.Point, bool) {
	next := image.Point{prev.X + 1, prev.Y}
	if next.X >= bounds.Max.X {
		next = image.Point{bounds.Min.X, prev.Y + 1}
	}
	last := image.Point{bounds.Max.X - 1, bounds.Max.Y - 1}
	return next, next != last
}
