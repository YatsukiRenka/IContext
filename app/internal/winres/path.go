package winres

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type point struct{ x, y float64 }

// Path contains closed or implicitly closed SVG subpaths.
type Path struct{ contours [][]point }

type pathParser struct {
	text    string
	pos     int
	comma   bool
	moved   bool
	current point
	start   point
	contour []point
	path    Path
}

// ParsePath supports M, m, L, l, A, a, Z and z, including repeated arguments.
func ParsePath(text string) (Path, error) {
	p := pathParser{text: text}
	var command byte
	for p.more() {
		if isLetter(p.text[p.pos]) {
			command = p.text[p.pos]
			p.pos++
			p.comma = false
		}
		if err := p.command(command); err != nil {
			return Path{}, fmt.Errorf("SVG path at byte %d: %w", p.pos, err)
		}
		command = repeatedCommand(command)
	}
	p.finish()
	return p.path, nil
}

func repeatedCommand(command byte) byte {
	switch command {
	case 'M':
		return 'L'
	case 'm':
		return 'l'
	case 'Z', 'z':
		return 0
	}
	return command
}

func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

func (p *pathParser) more() bool {
	p.space()
	return p.pos < len(p.text)
}

func (p *pathParser) space() {
	for p.pos < len(p.text) && strings.ContainsRune(" \t\r\n", rune(p.text[p.pos])) {
		p.pos++
	}
}

func (p *pathParser) prefix() error {
	p.space()
	if p.pos < len(p.text) && p.text[p.pos] == ',' {
		if !p.comma {
			return fmt.Errorf("unexpected comma")
		}
		p.pos++
		p.space()
	}
	p.comma = true
	if p.pos == len(p.text) {
		return fmt.Errorf("missing number")
	}
	return nil
}

func (p *pathParser) digits() int {
	start := p.pos
	for p.pos < len(p.text) && p.text[p.pos] >= '0' && p.text[p.pos] <= '9' {
		p.pos++
	}
	return p.pos - start
}

func (p *pathParser) sign() {
	if p.pos < len(p.text) && (p.text[p.pos] == '+' || p.text[p.pos] == '-') {
		p.pos++
	}
}

func (p *pathParser) number() (float64, error) {
	if err := p.prefix(); err != nil {
		return 0, err
	}
	start := p.pos
	p.sign()
	digits := p.digits()
	if p.pos < len(p.text) && p.text[p.pos] == '.' {
		p.pos++
		digits += p.digits()
	}
	if digits == 0 {
		return 0, fmt.Errorf("expected number")
	}
	if p.pos < len(p.text) && (p.text[p.pos] == 'e' || p.text[p.pos] == 'E') {
		p.pos++
		p.sign()
		if p.digits() == 0 {
			return 0, fmt.Errorf("missing exponent")
		}
	}
	value, err := strconv.ParseFloat(p.text[start:p.pos], 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("invalid finite number")
	}
	return value, nil
}

func (p *pathParser) numbers(count int) ([]float64, error) {
	values := make([]float64, count)
	for i := range values {
		value, err := p.number()
		if err != nil {
			return nil, err
		}
		values[i] = value
	}
	return values, nil
}

func (p *pathParser) flag() (bool, error) {
	if err := p.prefix(); err != nil {
		return false, err
	}
	c := p.text[p.pos]
	if c != '0' && c != '1' {
		return false, fmt.Errorf("arc flag must be 0 or 1")
	}
	p.pos++
	return c == '1', nil
}

func (p *pathParser) command(command byte) error {
	if !p.moved && command != 'M' && command != 'm' {
		return fmt.Errorf("path must start with moveto")
	}
	switch command {
	case 'M', 'm', 'L', 'l':
		return p.line(command)
	case 'A', 'a':
		return p.arc(command == 'a')
	case 'Z', 'z':
		p.finish()
		p.current = p.start
		return nil
	default:
		return fmt.Errorf("unsupported or missing command %q", command)
	}
}

func (p *pathParser) endpoint(values []float64, relative bool) point {
	end := point{values[0], values[1]}
	if relative {
		end.x += p.current.x
		end.y += p.current.y
	}
	return end
}

func (p *pathParser) line(command byte) error {
	values, err := p.numbers(2)
	if err != nil {
		return err
	}
	end := p.endpoint(values, command == 'm' || command == 'l')
	if command == 'M' || command == 'm' {
		p.finish()
		p.start, p.current, p.moved = end, end, true
	}
	p.append(end)
	return nil
}

func (p *pathParser) append(end point) {
	if len(p.contour) == 0 {
		p.contour = append(p.contour, p.current)
	}
	if p.contour[len(p.contour)-1] != end {
		p.contour = append(p.contour, end)
	}
	p.current = end
}

func (p *pathParser) finish() {
	if len(p.contour) > 1 {
		p.path.contours = append(p.path.contours, p.contour)
	}
	p.contour = nil
}

// Transform scales then translates a path without modifying its source.
func (p Path) Transform(scale, dx, dy float64) Path {
	result := Path{contours: make([][]point, len(p.contours))}
	for i, contour := range p.contours {
		result.contours[i] = make([]point, len(contour))
		for j, v := range contour {
			result.contours[i][j] = point{v.x*scale + dx, v.y*scale + dy}
		}
	}
	return result
}
