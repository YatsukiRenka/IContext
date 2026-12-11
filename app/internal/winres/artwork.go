package winres

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
)

// These are Fluent Layer20 paths, matching the mark in web/src/shared/styles.css.
const layerFilled = "M10.5 3.12a1 1 0 0 0-1 0L3.47 6.64a1 1 0 0 0 0 1.72l6.02 3.5a1 1 0 0 0 1 0l6.01-3.5a1 1 0 0 0 0-1.72zM3.07 9.65l6.44 3.62a1 1 0 0 0 .98 0l6.44-3.62a1 1 0 0 1-.42 1.26l-6 3.5a1 1 0 0 1-1.01 0l-6.01-3.5a1 1 0 0 1-.42-1.26m0 2.45 6.44 3.63a1 1 0 0 0 .98 0l6.44-3.63a1 1 0 0 1-.42 1.26l-6 3.5a1 1 0 0 1-1.01 0l-6.01-3.5a1 1 0 0 1-.42-1.26"

const layerRegular = "M10.5 3.12a1 1 0 0 0-1 0L3.47 6.64a1 1 0 0 0 0 1.72l6.02 3.5a1 1 0 0 0 1 0l6.01-3.5a1 1 0 0 0 0-1.72zm-1 1.16a1 1 0 0 1 1 0L16 7.5l-5.5 3.2a1 1 0 0 1-1 0L3.99 7.5zM3.06 9.65l6.44 3.62a1 1 0 0 0 .98 0l6.44-3.62a1 1 0 0 1-.42 1.26l-6 3.5a1 1 0 0 1-1.01 0l-6.01-3.5a1 1 0 0 1-.42-1.26m0 2.45 6.44 3.63a1 1 0 0 0 .98 0l6.44-3.63a1 1 0 0 1-.42 1.26l-6 3.5a1 1 0 0 1-1.01 0l-6.01-3.5a1 1 0 0 1-.42-1.26"

type TrayState struct {
	Name  string
	Color color.NRGBA
}

func AppSizes() []int  { return []int{16, 20, 24, 32, 40, 48, 64, 256} }
func TraySizes() []int { return []int{16, 20, 24, 32, 40, 48} }

func TrayStates() []TrayState {
	return []TrayState{
		{"ok", color.NRGBA{R: 28, G: 135, B: 89, A: 255}},
		{"degraded", color.NRGBA{R: 221, G: 153, B: 20, A: 255}},
		{"offline", color.NRGBA{R: 211, G: 69, B: 69, A: 255}},
	}
}

func AppImage(size int) (*image.NRGBA, error) {
	inset := 0.0
	if size >= 24 {
		inset = math.Round(float64(size) / 16)
	}
	return brandImage(size, inset)
}

func brandImage(size int, inset float64) (*image.NRGBA, error) {
	if size < 1 || size > 256 {
		return nil, fmt.Errorf("icon size must be between 1 and 256")
	}
	tile, err := ParsePath("M10 0L26 0A10 10 0 0 1 36 10L36 26A10 10 0 0 1 26 36L10 36A10 10 0 0 1 0 26L0 10A10 10 0 0 1 10 0Z")
	if err != nil {
		return nil, err
	}
	side := float64(size) - 2*inset
	tile = tile.Transform(side/36, inset, inset)
	glyph := layerFilled
	if size >= 48 {
		glyph = layerRegular
	}
	layer, err := ParsePath(glyph)
	if err != nil {
		return nil, err
	}
	// The 24/36 glyph box is centered; its SVG viewBox is 20 by 20.
	layer = layer.Transform(side/30, inset+side/6, inset+side/6)
	result := image.NewNRGBA(image.Rect(0, 0, size, size))
	blue := image.NewUniform(color.NRGBA{R: 15, G: 108, B: 189, A: 255})
	draw.DrawMask(result, result.Bounds(), blue, image.Point{}, Rasterize(tile, size, size), image.Point{}, draw.Src)
	glyphMask := Rasterize(layer, size, size)
	strengthenSmallGlyph(glyphMask, size)
	draw.DrawMask(result, result.Bounds(), image.White, image.Point{}, glyphMask, image.Point{}, draw.Over)
	return result, nil
}

func strengthenSmallGlyph(mask *image.Alpha, size int) {
	if size > 20 {
		return
	}
	// Preserve the two subpixel lower layers at 100% and 125% desktop scaling.
	for i, alpha := range mask.Pix {
		mask.Pix[i] = uint8(math.Round(255 * math.Pow(float64(alpha)/255, .8)))
	}
}

func TrayImage(size int, fill color.NRGBA) (*image.NRGBA, error) {
	result, err := brandImage(size, 0)
	if err != nil {
		return nil, err
	}
	radius := float64(size) / 4
	center := float64(size) - radius
	ring := math.Max(1.25, float64(size)/16)
	outer, err := circleMask(size, center, radius+ring)
	if err != nil {
		return nil, err
	}
	dot, err := circleMask(size, center, radius)
	if err != nil {
		return nil, err
	}
	knockOut(result, outer)
	draw.DrawMask(result, result.Bounds(), image.NewUniform(fill), image.Point{}, dot, image.Point{}, draw.Over)
	return result, nil
}

func circleMask(size int, center, radius float64) (*image.Alpha, error) {
	path, err := ParsePath(fmt.Sprintf("M%g %gA%g %g 0 1 1 %g %gA%g %g 0 1 1 %g %gZ",
		center-radius, center, radius, radius, center+radius, center, radius, radius, center-radius, center))
	if err != nil {
		return nil, err
	}
	return Rasterize(path, size, size), nil
}

func knockOut(img *image.NRGBA, mask *image.Alpha) {
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			i := y*img.Stride + x*4
			img.Pix[i+3] = uint8((uint32(img.Pix[i+3])*uint32(255-mask.AlphaAt(x, y).A) + 127) / 255)
			if img.Pix[i+3] == 0 {
				clear(img.Pix[i : i+3])
			}
		}
	}
}
