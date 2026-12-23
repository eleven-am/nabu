package email

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"golang.org/x/image/vector"

	"github.com/eleven-am/nabu/internal/brand/horizon"
)

const (
	headerScale = 2
	contourStep = 10
)

type headerCache struct {
	once  sync.Once
	bytes []byte
	err   error
}

var headers = map[horizon.Variant]*headerCache{horizon.Calm: {}, horizon.Rising: {}}

// headerPNG returns the header image for variant as PNG bytes. Each variant is drawn
// once and the result reused.
func headerPNG(variant horizon.Variant) ([]byte, error) {
	cache := headers[variant]
	cache.once.Do(func() { cache.bytes, cache.err = renderHeader(variant) })
	return cache.bytes, cache.err
}

func renderHeader(variant horizon.Variant) ([]byte, error) {
	canvas := image.NewNRGBA(image.Rect(0, 0, horizon.Width*headerScale, horizon.Height*headerScale))
	for _, contour := range horizon.Contours(variant, contourStep) {
		stroke(canvas, contour.Points, contour.Width, withAlpha(contour.Ink, contour.Opacity))
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, canvas); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

func withAlpha(base color.NRGBA, alpha float64) color.NRGBA {
	base.A = uint8(math.Round(alpha * 255))
	return base
}

func stroke(canvas *image.NRGBA, line []horizon.Point, width float64, ink color.NRGBA) {
	size := canvas.Bounds().Size()
	rasterizer := vector.NewRasterizer(size.X, size.Y)
	half := width * headerScale / 2
	for i := 1; i < len(line); i++ {
		from := horizon.Point{X: line[i-1].X * headerScale, Y: line[i-1].Y * headerScale}
		to := horizon.Point{X: line[i].X * headerScale, Y: line[i].Y * headerScale}
		length := math.Hypot(to.X-from.X, to.Y-from.Y)
		nx, ny := -(to.Y-from.Y)/length*half, (to.X-from.X)/length*half
		rasterizer.MoveTo(float32(from.X+nx), float32(from.Y+ny))
		rasterizer.LineTo(float32(to.X+nx), float32(to.Y+ny))
		rasterizer.LineTo(float32(to.X-nx), float32(to.Y-ny))
		rasterizer.LineTo(float32(from.X-nx), float32(from.Y-ny))
		rasterizer.ClosePath()
	}
	rasterizer.Draw(canvas, canvas.Bounds(), image.NewUniform(ink), image.Point{})
}
