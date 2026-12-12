package horizon_test

import (
	"image/color"
	"math"
	"testing"

	"github.com/eleven-am/nabu/internal/brand/horizon"
)

func TestCalmContoursReproduceTheApprovedDesignHorizon(t *testing.T) {
	contours := horizon.Contours(horizon.Calm, 3)
	if len(contours) != 15 {
		t.Fatalf("contours = %d, want 15", len(contours))
	}
	points := []struct {
		contour, point int
		x, y           float64
	}{
		{0, 0, -20, 14.5}, {0, 1, -17, 14.7}, {0, 213, 619, 11.3},
		{1, 0, -20, 31.3}, {4, 0, -20, 86.4}, {9, 0, -20, 149.0}, {9, 1, -17, 149.1},
		{14, 0, -20, 196.6}, {14, 213, 619, 196.4},
	}
	for _, want := range points {
		got := contours[want.contour].Points[want.point]
		if got.X != want.x || math.Abs(got.Y-want.y) > 0.05 {
			t.Errorf("contour %d point %d = (%.1f, %.2f), design has (%.1f, %.1f)", want.contour, want.point, got.X, got.Y, want.x, want.y)
		}
	}
	for index, want := range []float64{0.180, 0.201, 0.223, 0.244, 0.265, 0.287, 0.308, 0.329, 0.351, 0.95, 0.393, 0.415, 0.436, 0.457, 0.479} {
		if got := contours[index].Opacity; math.Abs(got-want) > 0.0005 {
			t.Errorf("contour %d opacity = %.3f, design has %.3f", index, got, want)
		}
	}
	accent := contours[9]
	if accent.Width != 1.6 || accent.Ink != (color.NRGBA{R: 224, G: 100, B: 58, A: 255}) || contours[0].Width != 1 || contours[0].Ink != (color.NRGBA{R: 138, G: 133, B: 124, A: 255}) {
		t.Errorf("accent %+v / contour %+v differ from the design strokes", accent, contours[0])
	}
}

func TestSamplingOnlyChangesHowDenselyTheSameCurveIsTraced(t *testing.T) {
	for _, variant := range []horizon.Variant{horizon.Calm, horizon.Rising} {
		coarse, fine := horizon.Contours(variant, 10), horizon.Contours(variant, 5)
		for index := range coarse {
			if len(coarse[index].Points) != 65 {
				t.Fatalf("contour %d has %d points at step 10, want 65", index, len(coarse[index].Points))
			}
			for point, want := range coarse[index].Points {
				if got := fine[index].Points[2*point]; got != want {
					t.Errorf("variant %d contour %d: step 5 point %v differs from step 10 point %v", variant, index, got, want)
				}
			}
		}
	}
}

func TestRisingDiffersFromCalmOnlyOnTheAccent(t *testing.T) {
	calm, rising := horizon.Contours(horizon.Calm, 10), horizon.Contours(horizon.Rising, 10)
	for index := range calm {
		same := calm[index].Points[30] == rising[index].Points[30]
		if same != (index != 9) {
			t.Errorf("contour %d: calm and rising equal = %v", index, same)
		}
	}
}
