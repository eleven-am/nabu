package horizon

import (
	"image/color"
	"math"
)

type Variant int

const (
	Calm Variant = iota
	Rising
)

const (
	Width  = 600
	Height = 200
)

const (
	contourCount   = 15
	contourSpacing = 13
	contourTop     = 16
	accentContour  = 9
	accentWidth    = 1.6
	contourWidth   = 1.0
	accentOpacity  = 0.95
	overhang       = 20
)

var (
	contourInk    = color.NRGBA{R: 138, G: 133, B: 124, A: 255}
	contourAccent = color.NRGBA{R: 224, G: 100, B: 58, A: 255}
)

type Point struct{ X, Y float64 }

type Contour struct {
	Points  []Point
	Width   float64
	Ink     color.NRGBA
	Opacity float64
}

func Contours(variant Variant, step int) []Contour {
	contours := make([]Contour, 0, contourCount)
	for index := range contourCount {
		if index == accentContour {
			contours = append(contours, Contour{Points: accentLine(index, variant, step), Width: accentWidth, Ink: contourAccent, Opacity: accentOpacity})
			continue
		}
		contours = append(contours, Contour{Points: contourLine(index, step), Width: contourWidth, Ink: contourInk, Opacity: 0.18 + 0.32*float64(index)/contourCount})
	}
	return contours
}

func contourLine(index, step int) []Point {
	baseline := float64(contourTop + index*contourSpacing)
	amplitude := 6 + math.Sin(float64(index)/4)*12
	phase := float64(index) * 0.38
	var line []Point
	for x := -overhang; x <= Width+overhang; x += step {
		fx := float64(x)
		wave := math.Sin(fx/120+phase)*amplitude + math.Sin(fx/47+phase*1.7)*(amplitude/5)
		line = append(line, Point{fx, baseline + wave})
	}
	return line
}

func accentLine(index int, variant Variant, step int) []Point {
	baseline := float64(contourTop + index*contourSpacing)
	var line []Point
	for x := -overhang; x <= Width+overhang; x += step {
		fx := float64(x)
		if variant == Rising {
			rise := 1 / (1 + math.Exp(-(fx-Width*0.62)/14))
			line = append(line, Point{fx, baseline + 28 - 44*rise + math.Sin(fx/90)*2})
			continue
		}
		line = append(line, Point{fx, baseline + 10 + math.Sin(fx/110+1.2)*7})
	}
	return line
}
