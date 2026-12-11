package winres

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

func versionResource(description, filename, version string) ([]byte, error) {
	parts, err := versionParts(version)
	if err != nil {
		return nil, err
	}
	strings := [][2]string{
		{"FileDescription", description},
		{"FileVersion", version},
		{"InternalName", filename},
		{"OriginalFilename", filename},
		{"ProductName", "IContext"},
		{"ProductVersion", version},
	}
	var entries [][]byte
	for _, entry := range strings {
		value := utf16z(entry[1])
		entries = append(entries, versionBlock(entry[0], 1, uint16(len(value)/2), value))
	}
	table := versionBlock("040904B0", 1, 0, nil, entries...)
	stringInfo := versionBlock("StringFileInfo", 1, 0, nil, table)
	translation := versionBlock("Translation", 0, 4, []byte{0x09, 0x04, 0xb0, 0x04})
	varInfo := versionBlock("VarFileInfo", 1, 0, nil, translation)
	fixed := fixedVersion(parts)
	return versionBlock("VS_VERSION_INFO", 0, uint16(len(fixed)), fixed, stringInfo, varInfo), nil
}

func versionParts(version string) ([4]uint16, error) {
	var result [4]uint16
	parts := strings.Split(version, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return result, fmt.Errorf("version needs 1 to 4 numeric components")
	}
	for i, part := range parts {
		value, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return result, fmt.Errorf("invalid version %q: %w", version, err)
		}
		result[i] = uint16(value)
	}
	return result, nil
}

func fixedVersion(v [4]uint16) []byte {
	ms, ls := uint32(v[0])<<16|uint32(v[1]), uint32(v[2])<<16|uint32(v[3])
	values := []uint32{0xfeef04bd, 0x10000, ms, ls, ms, ls, 0x3f, 0, 0x40004, 1, 0, 0, 0}
	data := make([]byte, 4*len(values))
	for i, value := range values {
		little.PutUint32(data[i*4:], value)
	}
	return data
}

func utf16z(text string) []byte {
	words := utf16.Encode([]rune(text))
	data := make([]byte, (len(words)+1)*2)
	for i, word := range words {
		little.PutUint16(data[2*i:], word)
	}
	return data
}

func align4(value int) int { return (value + 3) &^ 3 }

func pad4(data []byte) []byte { return append(data, make([]byte, align4(len(data))-len(data))...) }

func versionBlock(key string, kind, valueLength uint16, value []byte, children ...[]byte) []byte {
	data := make([]byte, 6)
	little.PutUint16(data[2:4], valueLength)
	little.PutUint16(data[4:6], kind)
	data = pad4(append(data, utf16z(key)...))
	data = append(data, value...)
	for _, child := range children {
		data = append(pad4(data), child...)
	}
	little.PutUint16(data[0:2], uint16(len(data)))
	return data
}
