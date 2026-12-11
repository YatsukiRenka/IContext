package winres

import (
	"bytes"
	"debug/pe"
	"fmt"
	"image/png"
	"path/filepath"
)

// CheckExecutable rejects builds without the complete application icon and version.
func CheckExecutable(path, description, version string) error {
	file, err := pe.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if file.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || file.OptionalHeader == nil {
		return fmt.Errorf("expected a linked Windows AMD64 executable")
	}
	entries, err := sectionResources(file)
	if err != nil {
		return err
	}
	for _, id := range []uint16{3, 32512} {
		if err := checkIconGroup(entries, id); err != nil {
			return err
		}
	}
	info := entries[resourceKey{rtVersion, 1, language}]
	return checkVersion(info, description, filepath.Base(path), version)
}

func checkIconGroup(entries map[resourceKey][]byte, id uint16) error {
	group := entries[resourceKey{rtGroupIcon, id, language}]
	sizes := AppSizes()
	if len(group) != 6+14*len(sizes) || little.Uint16(group) != 0 || little.Uint16(group[2:]) != 1 || int(little.Uint16(group[4:])) != len(sizes) {
		return fmt.Errorf("missing or invalid icon group %d", id)
	}
	for i, size := range sizes {
		entry := group[6+i*14 : 6+(i+1)*14]
		iconID := little.Uint16(entry[12:])
		icon := entries[resourceKey{rtIcon, iconID, language}]
		if entry[0] != byte(size) || entry[1] != byte(size) || little.Uint16(entry[4:]) != 1 || little.Uint16(entry[6:]) != 32 || uint32(len(icon)) != little.Uint32(entry[8:]) {
			return fmt.Errorf("icon group %d entry %d does not match its image", id, i)
		}
		if err := checkIconPayload(icon, size); err != nil {
			return fmt.Errorf("icon %d: %w", iconID, err)
		}
	}
	return nil
}

func checkIconPayload(data []byte, size int) error {
	if size == 256 {
		if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			return fmt.Errorf("256px image is not PNG")
		}
		img, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || img.Width != size || img.Height != size {
			return fmt.Errorf("invalid 256px PNG dimensions or data")
		}
		return nil
	}
	length := 40 + 4*size*size + ((size+31)/32*4)*size
	if len(data) != length || little.Uint32(data) != 40 || little.Uint32(data[4:]) != uint32(size) || little.Uint32(data[8:]) != uint32(2*size) {
		return fmt.Errorf("invalid DIB dimensions or AND mask length")
	}
	if little.Uint16(data[12:]) != 1 || little.Uint16(data[14:]) != 32 || little.Uint32(data[16:]) != 0 {
		return fmt.Errorf("expected uncompressed 32bpp DIB")
	}
	return nil
}
