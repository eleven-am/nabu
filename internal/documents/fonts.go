package documents

import (
	_ "embed"
	"math"
	"sync"

	"golang.org/x/image/font/sfnt"
)

type face int

const (
	extraLight face = iota
	light
	regular
	medium
	mono
)

var (
	//go:embed fonts/Geist-ExtraLight.ttf
	geistExtraLight []byte
	//go:embed fonts/Geist-Light.ttf
	geistLight []byte
	//go:embed fonts/Geist-Regular.ttf
	geistRegular []byte
	//go:embed fonts/Geist-Medium.ttf
	geistMedium []byte
	//go:embed fonts/GeistMono-Regular.ttf
	geistMono []byte
)

type typeface struct {
	family        string
	data          []byte
	tabularFigure float64
}

var typefaces = [...]typeface{
	extraLight: {family: "geist-extralight", data: geistExtraLight, tabularFigure: 0.600},
	light:      {family: "geist-light", data: geistLight, tabularFigure: 0.600},
	regular:    {family: "geist-regular", data: geistRegular, tabularFigure: 0.600},
	medium:     {family: "geist-medium", data: geistMedium, tabularFigure: 0.612},
	mono:       {family: "geist-mono", data: geistMono, tabularFigure: 0.600},
}

const (
	fontAscent  = 1.005
	fontDescent = 0.295
)

var parsedOutlines = sync.OnceValues(func() ([]*sfnt.Font, error) {
	outlines := make([]*sfnt.Font, len(typefaces))
	for f, typeface := range typefaces {
		outline, err := sfnt.Parse(typeface.data)
		if err != nil {
			return nil, err
		}
		outlines[f] = outline
	}
	return outlines, nil
})

func ascent(size float64) float64 {
	return roundedToPixel(fontAscent * size)
}

func descent(size float64) float64 {
	return roundedToPixel(fontDescent * size)
}

func roundedToPixel(points float64) float64 {
	return math.Round(points/pointsPerPixel) * pointsPerPixel
}
