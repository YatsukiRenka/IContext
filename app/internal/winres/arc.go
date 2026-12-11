package winres

import (
	"fmt"
	"math"
)

func (p *pathParser) arc(relative bool) error {
	values, err := p.numbers(3)
	if err != nil {
		return err
	}
	large, err := p.flag()
	if err != nil {
		return err
	}
	sweep, err := p.flag()
	if err != nil {
		return err
	}
	endValues, err := p.numbers(2)
	if err != nil {
		return err
	}
	end := p.endpoint(endValues, relative)
	points, err := flattenArc(p.current, end, values[0], values[1], values[2], large, sweep)
	if err != nil {
		return err
	}
	for _, v := range points {
		p.append(v)
	}
	return nil
}

// SVG endpoint-to-center conversion; subdivision bounds the chord error to .001 units.
func flattenArc(start, end point, rx, ry, rotation float64, large, sweep bool) ([]point, error) {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if start == end {
		return nil, nil
	}
	if rx == 0 || ry == 0 {
		return []point{end}, nil
	}
	sin, cos := math.Sincos(math.Mod(rotation, 360) * math.Pi / 180)
	dx, dy := (start.x-end.x)/2, (start.y-end.y)/2
	x, y := cos*dx+sin*dy, -sin*dx+cos*dy
	scale := math.Hypot(x/rx, y/ry)
	if scale > 1 {
		rx, ry = rx*scale, ry*scale
	}
	u, v := x/rx, y/ry
	factor := math.Sqrt(math.Max(0, (1-u*u-v*v)/(u*u+v*v)))
	if large == sweep {
		factor = -factor
	}
	cx, cy := factor*rx*v, -factor*ry*u
	center := point{cos*cx - sin*cy + (start.x+end.x)/2, sin*cx + cos*cy + (start.y+end.y)/2}
	angle := math.Atan2((y-cy)/ry, (x-cx)/rx)
	delta := math.Atan2((-y-cy)/ry, (-x-cx)/rx) - angle
	if sweep && delta < 0 {
		delta += 2 * math.Pi
	}
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	}
	step := 2 * math.Acos(1-math.Min(.001/math.Max(rx, ry), 1))
	segments := math.Ceil(math.Abs(delta) / step)
	if math.IsNaN(segments) || math.IsInf(segments, 0) || segments > 65536 || segments < 1 {
		return nil, fmt.Errorf("arc geometry exceeds rasterizer limits")
	}
	result := make([]point, int(segments))
	for i := range result {
		s, c := math.Sincos(angle + delta*float64(i+1)/segments)
		result[i] = point{center.x + cos*rx*c - sin*ry*s, center.y + sin*rx*c + cos*ry*s}
	}
	result[len(result)-1] = end
	return result, nil
}
