package winres

import (
	"math"
	"reflect"
	"testing"
)

func mustPath(t *testing.T, text string) Path {
	t.Helper()
	path, err := ParsePath(text)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImplicitLinetoAndCompactNumbers(t *testing.T) {
	for _, text := range []string{
		"M.98-.42 2-.42 2 1 .98 1z",
		"m.98,-.42 l1.02,0 0,1.42 -1.02,0Z",
		"M9.8e-1 -4.2E-1L2 -.42L2 1L.98 1Z",
	} {
		path := mustPath(t, text)
		want := [][]point{{{.98, -.42}, {2, -.42}, {2, 1}, {.98, 1}}}
		if !reflect.DeepEqual(path.contours, want) {
			t.Fatalf("%q: got %v, want %v", text, path.contours, want)
		}
	}
}

func TestRelativeMovetoAfterCloseAndTransform(t *testing.T) {
	path := mustPath(t, "M1 1l2 0 0 2z m3 0 1 0 0 1z")
	if got := path.contours[1][0]; got != (point{4, 1}) {
		t.Fatalf("relative moveto after close = %v", got)
	}
	transformed := path.Transform(2, -1, 3)
	if transformed.contours[1][0] != (point{7, 5}) || path.contours[1][0] != (point{4, 1}) {
		t.Fatal("transform must scale and translate without mutating source")
	}
}

func TestRelativeAbsoluteAndCompactArcFlags(t *testing.T) {
	abs := mustPath(t, "M2 1A1 1 0 0 1 0 1A1 1 0 0 1 2 1Z")
	for _, text := range []string{
		"M2 1a1 1 0 0 1-2 0 1 1 0 0 1 2 0z",
		"M2 1A1 1 0 010 1A1 1 0 012 1Z",
	} {
		path := mustPath(t, text)
		if !reflect.DeepEqual(path, abs) {
			t.Fatalf("relative/compact arc differs: %q", text)
		}
	}
	points := abs.contours[0]
	if len(points) < 60 || points[len(points)-1] != (point{2, 1}) {
		t.Fatalf("arc flattening/end point: %v", points)
	}
	for _, p := range points {
		if math.Abs(math.Hypot(p.x-1, p.y-1)-1) > .000001 {
			t.Fatalf("point off circle: %v", p)
		}
	}
}

func TestArcRotationRadiusCorrectionAndDegeneracy(t *testing.T) {
	rotated := mustPath(t, "M2 1A2 1 90 0 1 2 5A2 1 90 0 1 2 1Z")
	for _, p := range rotated.contours[0] {
		if math.Abs((p.x-2)*(p.x-2)+(p.y-3)*(p.y-3)/4-1) > .000001 {
			t.Fatalf("rotated ellipse point off curve: %v", p)
		}
	}
	corrected := mustPath(t, "M0 0A.1 .1 0 0 1 2 0")
	for _, p := range corrected.contours[0] {
		if math.Abs(math.Hypot(p.x-1, p.y)-1) > .000001 {
			t.Fatalf("undersized radii were not scaled: %v", p)
		}
	}
	line := mustPath(t, "M0 0a0 1 0 0 1 1 1a1 1 0 0 1 0 0")
	if !reflect.DeepEqual(line.contours, [][]point{{{0, 0}, {1, 1}}}) {
		t.Fatalf("degenerate arcs = %v", line.contours)
	}
}

func TestMalformedPathsReturnErrors(t *testing.T) {
	for _, text := range []string{
		"0 0", "L0 0", "Z", "M", "M0", "M0 0 L", "M0 0 1", "M0,,0", "M,0 0",
		"M0 0,", "M0 0Z1 1", "M. 0", "M1e 0", "M1e999 0", "MNaN 0",
		"M0 0H1", "M0 0C1 1 2 2 3 3", "M0 0A1 1 0 2 1 3 3",
		"M0 0A1 1 0 0 .5 3 3", "M0 0a1 1 0 0 1 2",
	} {
		if _, err := ParsePath(text); err == nil {
			t.Errorf("accepted malformed path %q", text)
		}
	}
}

func TestLargeArcUsesLongRoute(t *testing.T) {
	for _, large := range []bool{false, true} {
		points, err := flattenArc(point{1, 0}, point{0, 1}, 1, 1, 0, large, true)
		if err != nil {
			t.Fatal(err)
		}
		maxX, maxY := 0.0, 0.0
		for _, p := range points {
			maxX, maxY = math.Max(maxX, p.x), math.Max(maxY, p.y)
		}
		if large && (maxX < 1.99 || maxY < 1.99) || !large && (maxX > 1 || maxY > 1) {
			t.Fatalf("large=%v: arc bounds %f,%f", large, maxX, maxY)
		}
		if points[len(points)-1] != (point{0, 1}) {
			t.Fatal("arc must end at the exact requested point")
		}
	}
}

func TestBrandPathsParseAllSubpaths(t *testing.T) {
	if got := len(mustPath(t, layerFilled).contours); got != 3 {
		t.Fatalf("filled contours = %d", got)
	}
	if got := len(mustPath(t, layerRegular).contours); got != 4 {
		t.Fatalf("regular contours = %d", got)
	}
}
