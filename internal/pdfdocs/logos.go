package pdfdocs

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	logoQuality   = 90
	maxLogoPixels = 1024
)

// logoPrints caches payee logos converted for printing, keyed by the stored image
// bytes, so a logo that appears on many entries is converted once.
type logoPrints map[string][]byte

// of returns the printable JPEG of logo, or nil when there is no logo or its image
// cannot be decoded.
func (prints logoPrints) of(logo *store.LogoContent) []byte {
	if logo == nil {
		return nil
	}
	key := string(logo.Bytes)
	if printed, seen := prints[key]; seen {
		return printed
	}
	printed := jpegOnWhite(logo.Bytes)
	prints[key] = printed
	return printed
}

// jpegOnWhite converts a stored GIF, JPEG, PNG or WebP image to a JPEG with any
// transparency flattened onto white. It returns nil when the image cannot be decoded
// or encoded.
func jpegOnWhite(stored []byte) []byte {
	if !withinLogoPixelCap(stored) {
		return nil
	}
	decoded, _, err := image.Decode(bytes.NewReader(stored))
	if err != nil {
		return nil
	}
	bounds := decoded.Bounds()
	flattened := image.NewRGBA(bounds)
	draw.Draw(flattened, bounds, image.White, image.Point{}, draw.Src)
	draw.Draw(flattened, bounds, decoded, bounds.Min, draw.Over)
	var printed bytes.Buffer
	if err := jpeg.Encode(&printed, flattened, &jpeg.Options{Quality: logoQuality}); err != nil {
		return nil
	}
	return printed.Bytes()
}

func withinLogoPixelCap(stored []byte) bool {
	header, _, err := image.DecodeConfig(bytes.NewReader(stored))
	return err == nil && header.Width <= maxLogoPixels && header.Height <= maxLogoPixels
}
