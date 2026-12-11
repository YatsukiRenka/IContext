package winres

import (
	"bytes"
	"fmt"
	"unicode/utf16"
)

type versionNode struct {
	key      string
	kind     uint16
	value    []byte
	children []versionNode
}

func decodeVersion(data []byte) (versionNode, error) {
	var node versionNode
	if len(data) < 6 {
		return node, fmt.Errorf("truncated version block")
	}
	length := int(little.Uint16(data))
	if length < 6 || length > len(data) {
		return node, fmt.Errorf("invalid version block length")
	}
	data = data[:length]
	node.kind = little.Uint16(data[4:])
	key, end, err := readUTF16(data, 6)
	if err != nil {
		return node, err
	}
	node.key = key
	valueLength := int(little.Uint16(data[2:]))
	if node.kind == 1 {
		valueLength *= 2
	}
	start := align4(end)
	if node.kind > 1 || start+valueLength > len(data) {
		return node, fmt.Errorf("invalid version value")
	}
	node.value = data[start : start+valueLength]
	for cursor := align4(start + valueLength); cursor < len(data); {
		child, err := decodeVersion(data[cursor:])
		if err != nil {
			return node, err
		}
		node.children = append(node.children, child)
		cursor = align4(cursor + int(little.Uint16(data[cursor:])))
	}
	return node, nil
}

func readUTF16(data []byte, start int) (string, int, error) {
	var words []uint16
	for i := start; i+1 < len(data); i += 2 {
		word := little.Uint16(data[i:])
		if word == 0 {
			return string(utf16.Decode(words)), i + 2, nil
		}
		words = append(words, word)
	}
	return "", 0, fmt.Errorf("unterminated UTF-16 version string")
}

func (n versionNode) child(key string) versionNode {
	for _, child := range n.children {
		if child.key == key {
			return child
		}
	}
	return versionNode{}
}

func checkVersion(data []byte, description, filename, version string) error {
	root, err := decodeVersion(data)
	if err != nil {
		return err
	}
	parts, err := versionParts(version)
	if err != nil {
		return err
	}
	if root.key != "VS_VERSION_INFO" || root.kind != 0 || !bytes.Equal(root.value, fixedVersion(parts)) {
		return fmt.Errorf("missing or incorrect fixed version information")
	}
	table := root.child("StringFileInfo").child("040904B0")
	for _, pair := range [][2]string{
		{"FileDescription", description}, {"FileVersion", version},
		{"InternalName", filename}, {"OriginalFilename", filename},
		{"ProductName", "IContext"}, {"ProductVersion", version},
	} {
		entry := table.child(pair[0])
		if entry.kind != 1 || !bytes.Equal(entry.value, utf16z(pair[1])) {
			return fmt.Errorf("version %s does not match %q", pair[0], pair[1])
		}
	}
	translation := root.child("VarFileInfo").child("Translation")
	if translation.kind != 0 || !bytes.Equal(translation.value, []byte{9, 4, 0xb0, 4}) {
		return fmt.Errorf("version translation must be 0409/1200")
	}
	return nil
}
