package winres

import (
	"math"
	"testing"
)

func TestExactSquareAndEmptyCoverage(t *testing.T) {
	for _, test := range []struct {
		text string
		want byte
	}{
		{"M0 0L4 0L4 4L0 4Z", 255},
		{"M0 0L4 0L4 4L0 4", 255},
		{"M-1 -1L5 -1L5 5L-1 5Z", 255},
		{"", 0},
		{" \n\t", 0},
		{"M0 0", 0},
	} {
		mask := Rasterize(mustPath(t, test.text), 4, 4)
		for i, got := range mask.Pix {
			if got != test.want {
				t.Fatalf("%q pixel %d = %d, want %d", test.text, i, got, test.want)
			}
		}
	}
}

func TestHalfPixelAntialiasing(t *testing.T) {
	for _, text := range []string{
		"M0 0L.5 0L.5 1L0 1Z",
		"M0 0L1 0L1 .5L0 .5Z",
		"M0 0L1 0L0 1Z",
	} {
		got := Rasterize(mustPath(t, text), 1, 1).AlphaAt(0, 0).A
		if got < 127 || got > 128 {
			t.Fatalf("half pixel alpha = %d for %q", got, text)
		}
	}
}

func TestNonzeroWindingAndHoles(t *testing.T) {
	outer := "M0 0L4 0L4 4L0 4Z"
	for _, test := range []struct {
		inner string
		want  byte
	}{
		{"M1 1L3 1L3 3L1 3Z", 255},
		{"M1 1L1 3L3 3L3 1Z", 0},
	} {
		mask := Rasterize(mustPath(t, outer+test.inner), 4, 4)
		if mask.AlphaAt(1, 1).A != test.want || mask.AlphaAt(0, 0).A != 255 {
			t.Fatalf("nonzero winding failed for %q: %v", test.inner, mask.Pix)
		}
	}
}

func TestArcFillAreaAndBothSweeps(t *testing.T) {
	for _, text := range []string{
		"M20 10A10 10 0 1 1 0 10A10 10 0 1 1 20 10Z",
		"M20 10A10 10 0 1 0 0 10A10 10 0 1 0 20 10Z",
	} {
		mask := Rasterize(mustPath(t, text), 20, 20)
		area := 0.0
		for _, alpha := range mask.Pix {
			area += float64(alpha) / 255
		}
		if math.Abs(area-math.Pi*100) > .1 {
			t.Fatalf("circle coverage = %f, want %f", area, math.Pi*100)
		}
	}
}
