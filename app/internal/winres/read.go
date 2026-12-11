package winres

import (
	"debug/pe"
	"fmt"
)

type resourceKey struct{ kind, id, lang uint16 }

type resourceReader struct {
	data    []byte
	base    uint32
	visited map[uint32]bool
	entries map[resourceKey][]byte
}

func sectionResources(file *pe.File) (map[resourceKey][]byte, error) {
	var section *pe.Section
	for _, candidate := range file.Sections {
		if candidate.Name != ".rsrc" {
			continue
		}
		if section != nil {
			return nil, fmt.Errorf("multiple .rsrc sections")
		}
		section = candidate
	}
	if section == nil {
		return nil, fmt.Errorf("missing .rsrc section")
	}
	data, err := section.Data()
	if err != nil {
		return nil, err
	}
	base := section.VirtualAddress
	if header, ok := file.OptionalHeader.(*pe.OptionalHeader64); ok {
		directory := header.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE]
		if directory.VirtualAddress != base || directory.Size == 0 || uint64(directory.Size) > uint64(len(data)) {
			return nil, fmt.Errorf("invalid resource data directory")
		}
		data = data[:directory.Size]
	}
	reader := resourceReader{data: data, base: base, visited: map[uint32]bool{}, entries: map[resourceKey][]byte{}}
	if err := reader.directory(0, 0, [3]uint16{}); err != nil {
		return nil, err
	}
	return reader.entries, nil
}

func bytesAt(data []byte, offset, length uint32) ([]byte, error) {
	end := uint64(offset) + uint64(length)
	if end > uint64(len(data)) {
		return nil, fmt.Errorf("resource offset %d length %d outside section", offset, length)
	}
	return data[offset:end], nil
}

func (r *resourceReader) directory(offset uint32, depth int, ids [3]uint16) error {
	if depth > 2 || offset%4 != 0 || r.visited[offset] {
		return fmt.Errorf("invalid resource directory depth, alignment or cycle")
	}
	r.visited[offset] = true
	header, err := bytesAt(r.data, offset, 16)
	if err != nil {
		return err
	}
	count := uint32(little.Uint16(header[14:16]))
	if little.Uint16(header[12:14]) != 0 || count == 0 {
		return fmt.Errorf("expected nonempty numeric resource directory")
	}
	entries, err := bytesAt(r.data, offset+16, count*8)
	if err != nil {
		return err
	}
	var previous uint32
	for i := range count {
		entry := entries[i*8 : (i+1)*8]
		id, target := little.Uint32(entry), little.Uint32(entry[4:])
		if id > 65535 || i > 0 && id <= previous {
			return fmt.Errorf("resource IDs are not strictly sorted uint16 values")
		}
		previous, ids[depth] = id, uint16(id)
		if err := r.child(target, depth, ids); err != nil {
			return err
		}
	}
	return nil
}

func (r *resourceReader) child(target uint32, depth int, ids [3]uint16) error {
	isDirectory := target&0x80000000 != 0
	if isDirectory != (depth < 2) {
		return fmt.Errorf("resource tree must have type, ID and language levels")
	}
	if isDirectory {
		return r.directory(target&0x7fffffff, depth+1, ids)
	}
	entry, err := bytesAt(r.data, target, 16)
	if err != nil {
		return err
	}
	rva, length := little.Uint32(entry), little.Uint32(entry[4:])
	if target%4 != 0 || rva < r.base || length == 0 || little.Uint32(entry[12:]) != 0 {
		return fmt.Errorf("invalid resource data entry")
	}
	payload, err := bytesAt(r.data, rva-r.base, length)
	if err != nil {
		return err
	}
	key := resourceKey{ids[0], ids[1], ids[2]}
	if _, exists := r.entries[key]; exists {
		return fmt.Errorf("duplicate resource leaf")
	}
	r.entries[key] = payload
	return nil
}
