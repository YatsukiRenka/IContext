package gui

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/color"
	"image/png"
	"testing"
)

func TestEmbeddedTrayIcons(t *testing.T) {
	icons := DefaultTrayIcons()
	cases := []struct {
		name  string
		data  []byte
		color color.NRGBA
	}{
		{"ok", icons.OK, color.NRGBA{R: 28, G: 135, B: 89, A: 255}},
		{"degraded", icons.Degraded, color.NRGBA{R: 221, G: 153, B: 20, A: 255}},
		{"offline", icons.Offline, color.NRGBA{R: 211, G: 69, B: 69, A: 255}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) { checkIcon(t, test.data, test.color) })
	}
}

func checkIcon(t *testing.T, data []byte, wantColor color.NRGBA) {
	t.Helper()
	if len(data) < 102 || !bytes.Equal(data[:6], []byte{0, 0, 1, 0, 6, 0}) {
		t.Fatal("expected an ICO with all six DPI sizes")
	}
	for index, size := range []int{16, 20, 24, 32, 40, 48} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			entry := data[6+index*16 : 6+(index+1)*16]
			length := int(binary.LittleEndian.Uint32(entry[8:12]))
			offset := int(binary.LittleEndian.Uint32(entry[12:16]))
			if offset < 102 || length < 1 || offset+length > len(data) {
				t.Fatal("ICO payload outside file")
			}
			image, err := png.Decode(bytes.NewReader(data[offset : offset+length]))
			if err != nil {
				t.Fatal(err)
			}
			if image.Bounds().Dx() != size || image.Bounds().Dy() != size {
				t.Fatalf("wrong image size: %v", image.Bounds())
			}
			if int(entry[0]) != size || int(entry[1]) != size {
				t.Fatal("ICO dimensions disagree with PNG")
			}
			if binary.LittleEndian.Uint16(entry[4:6]) != 1 || binary.LittleEndian.Uint16(entry[6:8]) != 32 {
				t.Fatal("tray image must be 32bpp with one plane")
			}
			center := size * 3 / 4
			if got := color.NRGBAModel.Convert(image.At(center, center)); got != wantColor {
				t.Fatalf("dot center color = %v, want %v", got, wantColor)
			}
			for _, pixel := range [][2]int{{0, 0}, {size - 1, 0}, {0, size - 1}, {size - 1, size - 1}, {center - size/4 - 1, center}, {center, center - size/4 - 1}} {
				if _, _, _, alpha := image.At(pixel[0], pixel[1]).RGBA(); alpha != 0 {
					t.Fatalf("corner/ring pixel %v must be transparent; alpha=%d", pixel, alpha)
				}
			}
			if got := color.NRGBAModel.Convert(image.At(1, size/2)); got != (color.NRGBA{R: 15, G: 108, B: 189, A: 255}) {
				t.Fatalf("brand tile color = %v", got)
			}
		})
	}
}
