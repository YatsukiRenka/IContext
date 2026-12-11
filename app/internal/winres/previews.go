package winres

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
)

var previewBackgrounds = []struct {
	name  string
	color color.NRGBA
}{
	{"light", color.NRGBA{R: 243, G: 243, B: 243, A: 255}},
	{"dark", color.NRGBA{R: 32, G: 32, B: 32, A: 255}},
}

// WritePreviews writes every requested image/background/scale plus compact contact sheets.
func WritePreviews(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var smallApps []*image.NRGBA
	for _, size := range AppSizes() {
		img, err := AppImage(size)
		if err != nil {
			return err
		}
		if err := writePreviewSet(dir, fmt.Sprintf("app-%03d", size), img); err != nil {
			return err
		}
		if size < 256 {
			smallApps = append(smallApps, img)
		}
	}
	if err := writeSheets(dir, "app", smallApps); err != nil {
		return err
	}
	return writeTrayPreviews(dir)
}

func writeTrayPreviews(dir string) error {
	for _, state := range TrayStates() {
		var images []*image.NRGBA
		for _, size := range TraySizes() {
			img, err := TrayImage(size, state.Color)
			if err != nil {
				return err
			}
			if err := writePreviewSet(dir, fmt.Sprintf("tray-%s-%03d", state.Name, size), img); err != nil {
				return err
			}
			images = append(images, img)
		}
		if err := writeSheets(dir, "tray-"+state.Name, images); err != nil {
			return err
		}
	}
	return nil
}

func writePreviewSet(dir, name string, img *image.NRGBA) error {
	for _, background := range previewBackgrounds {
		flat := flatten(img, background.color)
		for _, scale := range []int{1, 8} {
			path := filepath.Join(dir, fmt.Sprintf("%s-%s-%dx.png", name, background.name, scale))
			if err := writePNG(path, magnify(flat, scale)); err != nil {
				return err
			}
		}
	}
	return nil
}

func flatten(img image.Image, background color.NRGBA) *image.NRGBA {
	flat := image.NewNRGBA(img.Bounds())
	draw.Draw(flat, flat.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, image.Point{}, draw.Over)
	return flat
}

func magnify(img *image.NRGBA, scale int) *image.NRGBA {
	result := image.NewNRGBA(image.Rect(0, 0, img.Bounds().Dx()*scale, img.Bounds().Dy()*scale))
	for y := range result.Bounds().Dy() {
		for x := range result.Bounds().Dx() {
			result.SetNRGBA(x, y, img.NRGBAAt(x/scale, y/scale))
		}
	}
	return result
}

func writeSheets(dir, name string, images []*image.NRGBA) error {
	for _, background := range previewBackgrounds {
		sheet := contactSheet(images, background.color)
		if err := writePNG(filepath.Join(dir, name+"-"+background.name+"-sheet.png"), sheet); err != nil {
			return err
		}
	}
	return nil
}

func contactSheet(images []*image.NRGBA, background color.NRGBA) *image.NRGBA {
	width, height := 16, 0
	for _, img := range images {
		width += img.Bounds().Dx()*8 + 24
		height = max(height, img.Bounds().Dy()*8+112)
	}
	sheet := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(sheet, sheet.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
	x := 16
	for _, img := range images {
		size := img.Bounds().Dx()
		draw.Draw(sheet, image.Rect(x+size*7/2, 16, x+size*7/2+size, 16+size), img, image.Point{}, draw.Over)
		draw.Draw(sheet, image.Rect(x, 96, x+size*8, 96+size*8), magnify(img, 8), image.Point{}, draw.Over)
		x += size*8 + 24
	}
	return sheet
}

func writePNG(path string, img image.Image) error {
	data, err := encodePNG(img)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}
