package winres

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestAppICOIncludesAllSizesAndCorrectPayloads(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "gui", "icons", "app.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 134 || !bytes.Equal(data[:6], []byte{0, 0, 1, 0, 8, 0}) {
		t.Fatal("application ICO must have eight sizes")
	}
	end := uint32(134)
	for i, size := range []int{16, 20, 24, 32, 40, 48, 64, 256} {
		entry := data[6+i*16 : 6+(i+1)*16]
		length, offset := binary.LittleEndian.Uint32(entry[8:]), binary.LittleEndian.Uint32(entry[12:])
		if offset != end || entry[0] != byte(size) || entry[1] != byte(size) || binary.LittleEndian.Uint16(entry[4:]) != 1 || binary.LittleEndian.Uint16(entry[6:]) != 32 {
			t.Fatalf("invalid ICO entry for %dpx", size)
		}
		checkTestImage(t, testBytes(t, data, offset, length), size)
		end += length
	}
	if int(end) != len(data) {
		t.Fatal("ICO trailing or missing data")
	}
}

func TestAppTileInsetsAndGlyphVariants(t *testing.T) {
	blue := color.NRGBA{R: 15, G: 108, B: 189, A: 255}
	for _, size := range []int{16, 20, 24, 32, 40, 48, 64, 256} {
		img, err := AppImage(size)
		if err != nil {
			t.Fatal(err)
		}
		inset := 0
		if size >= 24 {
			inset = int(math.Round(float64(size) / 16))
		}
		for y := range inset {
			if img.NRGBAAt(size/2, y).A != 0 || img.NRGBAAt(size/2, size-1-y).A != 0 {
				t.Fatalf("%dpx tile must have %dpx inset", size, inset)
			}
		}
		if img.NRGBAAt(size/2, inset) != blue || img.NRGBAAt(inset, size/2) != blue || img.NRGBAAt(inset, inset).A != 0 {
			t.Fatalf("%dpx tile geometry/color", size)
		}
		y := int(float64(inset) + float64(size-2*inset)*5/12)
		center := img.NRGBAAt(size/2, y)
		if size < 48 && center.R < 240 || size >= 48 && center != blue {
			t.Fatalf("%dpx must use the required filled/regular glyph, center=%v", size, center)
		}
	}
}

func TestIconWriterRejectsInvalidImages(t *testing.T) {
	for _, images := range [][]IconImage{nil, {{0, []byte{1}}}, {{257, []byte{1}}}, {{16, nil}}} {
		if _, err := ICO(images); err == nil {
			t.Fatalf("accepted invalid ICO images %v", images)
		}
	}
}
