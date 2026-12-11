package winres

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
)

var little = binary.LittleEndian

type IconImage struct {
	Size int
	Data []byte
}

func appImages() ([]IconImage, error) {
	var images []IconImage
	for _, size := range AppSizes() {
		img, err := AppImage(size)
		if err != nil {
			return nil, err
		}
		data := dib(img)
		if size == 256 {
			data, err = encodePNG(img)
		}
		if err != nil {
			return nil, err
		}
		images = append(images, IconImage{size, data})
	}
	return images, nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var output bytes.Buffer
	err := png.Encode(&output, img)
	return output.Bytes(), err
}

func dib(img *image.NRGBA) []byte {
	size := img.Bounds().Dx()
	maskStride := (size + 31) / 32 * 4
	data := make([]byte, 40+size*size*4+size*maskStride)
	little.PutUint32(data[0:4], 40)
	little.PutUint32(data[4:8], uint32(size))
	little.PutUint32(data[8:12], uint32(size*2))
	little.PutUint16(data[12:14], 1)
	little.PutUint16(data[14:16], 32)
	little.PutUint32(data[20:24], uint32(size*size*4))
	for y := range size {
		writeDIBRow(data, img, size, y, maskStride)
	}
	return data
}

func writeDIBRow(data []byte, img *image.NRGBA, size, y, maskStride int) {
	row := size - 1 - y
	for x := range size {
		c := img.NRGBAAt(x, y)
		i := 40 + (row*size+x)*4
		copy(data[i:i+4], []byte{c.B, c.G, c.R, c.A})
		if c.A == 0 {
			data[40+size*size*4+row*maskStride+x/8] |= 0x80 >> (x % 8)
		}
	}
}

// ICO writes an icon directory with pre-encoded PNG or 32-bit DIB payloads.
func ICO(images []IconImage) ([]byte, error) {
	if len(images) == 0 || len(images) > 65535 {
		return nil, fmt.Errorf("ICO needs between 1 and 65535 images")
	}
	data := make([]byte, 6+16*len(images))
	little.PutUint16(data[2:4], 1)
	little.PutUint16(data[4:6], uint16(len(images)))
	for i, img := range images {
		if img.Size < 1 || img.Size > 256 || len(img.Data) == 0 {
			return nil, fmt.Errorf("invalid ICO image %d", i)
		}
		entry := data[6+16*i : 6+16*(i+1)]
		iconDimensions(entry, img)
		little.PutUint32(entry[12:16], uint32(len(data)))
		data = append(data, img.Data...)
	}
	return data, nil
}

func iconDimensions(entry []byte, img IconImage) {
	entry[0], entry[1] = byte(img.Size), byte(img.Size)
	little.PutUint16(entry[4:6], 1)
	little.PutUint16(entry[6:8], 32)
	little.PutUint32(entry[8:12], uint32(len(img.Data)))
}

func iconGroup(images []IconImage) []byte {
	data := make([]byte, 6+14*len(images))
	little.PutUint16(data[2:4], 1)
	little.PutUint16(data[4:6], uint16(len(images)))
	for i, img := range images {
		entry := data[6+14*i : 6+14*(i+1)]
		iconDimensions(entry, img)
		little.PutUint16(entry[12:14], uint16(i+1))
	}
	return data
}
