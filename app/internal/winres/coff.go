package winres

import (
	"debug/pe"
	"fmt"
	"sort"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	language    = 0x0409
)

type resource struct {
	kind, id, lang uint16
	data           []byte
}

type resourceNode struct {
	id       uint16
	offset   int
	children []*resourceNode
	data     []byte
	payload  int
	codePage uint32
}

func appObject(images []IconImage, description, filename, version string) ([]byte, error) {
	var resources []resource
	for i, img := range images {
		resources = append(resources, resource{rtIcon, uint16(i + 1), language, img.Data})
	}
	group := iconGroup(images)
	resources = append(resources, resource{rtGroupIcon, 3, language, group}, resource{rtGroupIcon, 32512, language, group})
	info, err := versionResource(description, filename, version)
	if err != nil {
		return nil, err
	}
	resources = append(resources, resource{rtVersion, 1, language, info})
	return resourceObject(resources)
}

func (n *resourceNode) child(id uint16) *resourceNode {
	for _, child := range n.children {
		if child.id == id {
			return child
		}
	}
	child := &resourceNode{id: id}
	n.children = append(n.children, child)
	return child
}

func resourceTree(resources []resource) (*resourceNode, error) {
	root := &resourceNode{}
	sort.Slice(resources, func(i, j int) bool {
		a, b := resources[i], resources[j]
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		if a.id != b.id {
			return a.id < b.id
		}
		return a.lang < b.lang
	})
	for _, r := range resources {
		node := root.child(r.kind).child(r.id).child(r.lang)
		if node.data != nil || len(r.data) == 0 {
			return nil, fmt.Errorf("duplicate or empty resource %d/%d/%d", r.kind, r.id, r.lang)
		}
		node.data = r.data
		if r.kind == rtVersion {
			node.codePage = 1200
		}
	}
	return root, nil
}

func layoutDirectories(node *resourceNode, cursor *int, leaves *[]*resourceNode) {
	if node.data != nil {
		*leaves = append(*leaves, node)
		return
	}
	node.offset = *cursor
	*cursor += 16 + 8*len(node.children)
	for _, child := range node.children {
		layoutDirectories(child, cursor, leaves)
	}
}

func writeDirectory(data []byte, node *resourceNode) {
	if node.data != nil {
		return
	}
	little.PutUint16(data[node.offset+14:], uint16(len(node.children)))
	for i, child := range node.children {
		entry := data[node.offset+16+i*8:]
		little.PutUint32(entry, uint32(child.id))
		offset := uint32(child.offset)
		if child.data == nil {
			offset |= 0x80000000
		}
		little.PutUint32(entry[4:], offset)
		writeDirectory(data, child)
	}
}

func resourceSection(resources []resource) ([]byte, []uint32, error) {
	root, err := resourceTree(resources)
	if err != nil {
		return nil, nil, err
	}
	cursor := 0
	var leaves []*resourceNode
	layoutDirectories(root, &cursor, &leaves)
	for _, leaf := range leaves {
		leaf.offset = cursor
		cursor += 16
	}
	for _, leaf := range leaves {
		leaf.payload = cursor
		cursor = align4(cursor + len(leaf.data))
	}
	data := make([]byte, cursor)
	writeDirectory(data, root)
	var relocations []uint32
	for _, leaf := range leaves {
		little.PutUint32(data[leaf.offset:], uint32(leaf.payload))
		little.PutUint32(data[leaf.offset+4:], uint32(len(leaf.data)))
		little.PutUint32(data[leaf.offset+8:], leaf.codePage)
		copy(data[leaf.payload:], leaf.data)
		relocations = append(relocations, uint32(leaf.offset))
	}
	return data, relocations, nil
}

// A single section symbol makes every resource data RVA relocatable by Go.
func resourceObject(resources []resource) ([]byte, error) {
	section, relocations, err := resourceSection(resources)
	if err != nil {
		return nil, err
	}
	const rawOffset = 20 + 40
	relocOffset := rawOffset + len(section)
	symbolOffset := align4(relocOffset + 10*len(relocations))
	data := make([]byte, symbolOffset+18*2+4)
	little.PutUint16(data, pe.IMAGE_FILE_MACHINE_AMD64)
	little.PutUint16(data[2:], 1)
	little.PutUint32(data[8:], uint32(symbolOffset))
	little.PutUint32(data[12:], 2)
	header := data[20:60]
	copy(header, ".rsrc")
	little.PutUint32(header[16:], uint32(len(section)))
	little.PutUint32(header[20:], rawOffset)
	little.PutUint32(header[24:], uint32(relocOffset))
	little.PutUint16(header[32:], uint16(len(relocations)))
	little.PutUint32(header[36:], pe.IMAGE_SCN_CNT_INITIALIZED_DATA|pe.IMAGE_SCN_MEM_READ|0x00300000) // Four-byte alignment.
	copy(data[rawOffset:], section)
	for i, offset := range relocations {
		entry := data[relocOffset+10*i:]
		little.PutUint32(entry, offset)
		little.PutUint16(entry[8:], 0x0003) // IMAGE_REL_AMD64_ADDR32NB; symbol index is zero.
	}
	symbol := data[symbolOffset:]
	copy(symbol, ".rsrc")
	little.PutUint16(symbol[12:], 1)
	symbol[16], symbol[17] = 3, 1 // Static section symbol with a section-definition auxiliary.
	little.PutUint32(symbol[18:], uint32(len(section)))
	little.PutUint16(symbol[22:], uint16(len(relocations)))
	little.PutUint32(data[len(data)-4:], 4)
	return data, nil
}
