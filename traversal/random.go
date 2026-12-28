package traversal

import (
	"image"
	"math/rand/v2"
)

// Random traverses an image in a random fashion.
func Random(prev image.Point, bounds image.Rectangle) (image.Point, bool) {
	x := bounds.Min.X + rand.IntN(bounds.Dx())
	y := bounds.Min.Y + rand.IntN(bounds.Dy())
	return image.Point{x, y}, true
}
