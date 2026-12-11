package winres

import (
	"image"
	"math"
	"sort"
)

type edge struct{ from, to point }
type crossing struct {
	x       float64
	winding int
}

// Rasterize uses nonzero winding, exact horizontal coverage and 32 vertical samples.
func Rasterize(path Path, width, height int) *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, width, height))
	edges := path.edges()
	row := make([]float64, width)
	intersections := make([]crossing, 0, len(edges))
	const samples = 32
	for y := range height {
		clear(row)
		for sample := range samples {
			sy := float64(y) + (float64(sample)+.5)/samples
			intersections = scanline(edges, sy, intersections[:0])
			fillSpans(row, intersections)
		}
		for x, coverage := range row {
			mask.Pix[y*mask.Stride+x] = uint8(math.Round(math.Min(1, coverage/samples) * 255))
		}
	}
	return mask
}

func (p Path) edges() []edge {
	var result []edge
	for _, contour := range p.contours {
		previous := contour[len(contour)-1]
		for _, current := range contour {
			if previous.y != current.y {
				result = append(result, edge{previous, current})
			}
			previous = current
		}
	}
	return result
}

func scanline(edges []edge, y float64, result []crossing) []crossing {
	for _, e := range edges {
		if y < math.Min(e.from.y, e.to.y) || y >= math.Max(e.from.y, e.to.y) {
			continue
		}
		winding := 1
		if e.to.y < e.from.y {
			winding = -1
		}
		x := e.from.x + (y-e.from.y)*(e.to.x-e.from.x)/(e.to.y-e.from.y)
		result = append(result, crossing{x, winding})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].x < result[j].x })
	return result
}

func fillSpans(row []float64, intersections []crossing) {
	winding := 0
	left := 0.0
	for _, v := range intersections {
		if winding != 0 {
			addSpan(row, left, v.x)
		}
		winding += v.winding
		left = v.x
	}
}

func addSpan(row []float64, left, right float64) {
	left, right = math.Max(0, left), math.Min(float64(len(row)), right)
	for x := int(math.Floor(left)); x < int(math.Ceil(right)); x++ {
		row[x] += math.Min(right, float64(x+1)) - math.Max(left, float64(x))
	}
}
