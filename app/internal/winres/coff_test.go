package winres

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

type testLeaf struct {
	entry, payload uint32
	data           []byte
}

func TestCommittedResourceObjects(t *testing.T) {
	for _, app := range []struct{ name, description string }{
		{"icontext-server", "IContext Server"},
		{"icontext-client", "IContext Client"},
	} {
		t.Run(app.name, func(t *testing.T) {
			path := filepath.Join("..", "..", "cmd", app.name, "rsrc_windows_amd64.syso")
			file, err := pe.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			leaves := inspectObject(t, file)
			checkGroups(t, leaves)
			checkVersionResource(t, leaves[resourceKey{16, 1, 0x0409}].data, app.description, app.name+".exe")
		})
	}
}

func inspectObject(t *testing.T, file *pe.File) map[resourceKey]testLeaf {
	t.Helper()
	if file.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || file.TimeDateStamp != 0 || len(file.Sections) != 1 || file.Sections[0].Name != ".rsrc" || file.OptionalHeader != nil {
		t.Fatal("expected deterministic AMD64 COFF with one .rsrc section")
	}
	if len(file.Symbols) != 1 || len(file.COFFSymbols) != 2 {
		t.Fatalf("symbols = %v, raw count = %d", file.Symbols, len(file.COFFSymbols))
	}
	symbol := file.Symbols[0]
	if symbol.Name != ".rsrc" || symbol.StorageClass != 3 || symbol.SectionNumber != 1 || symbol.Value != 0 || symbol.Type != 0 || file.COFFSymbols[0].NumberOfAuxSymbols != 1 {
		t.Fatalf("expected static .rsrc section symbol: %+v", symbol)
	}
	section := file.Sections[0]
	auxiliary, err := file.COFFSymbolReadSectionDefAux(0)
	if err != nil || auxiliary.Size != section.Size || auxiliary.NumRelocs != 11 {
		t.Fatalf("invalid section-definition auxiliary: %+v (%v)", auxiliary, err)
	}
	data, err := section.Data()
	if err != nil {
		t.Fatal(err)
	}
	leaves := map[resourceKey]testLeaf{}
	walkTestDirectory(t, data, 0, 0, [3]uint16{}, map[uint32]bool{}, leaves)
	if len(leaves) != 11 || len(section.Relocs) != len(leaves) {
		t.Fatalf("leaves=%d relocations=%d, want 11 of each", len(leaves), len(section.Relocs))
	}
	addresses := map[uint32]bool{}
	for _, relocation := range section.Relocs {
		if relocation.Type != 0x0003 || relocation.SymbolTableIndex != 0 || addresses[relocation.VirtualAddress] {
			t.Fatalf("invalid or duplicate ADDR32NB relocation: %+v", relocation)
		}
		addresses[relocation.VirtualAddress] = true
	}
	for key, leaf := range leaves {
		if !addresses[leaf.entry] || leaf.payload%4 != 0 || key.lang != 0x0409 || key.kind != 3 && key.kind != 14 && key.kind != 16 {
			t.Fatalf("invalid resource %v at entry %d payload %d", key, leaf.entry, leaf.payload)
		}
	}
	return leaves
}

func testBytes(t *testing.T, data []byte, offset, length uint32) []byte {
	t.Helper()
	if uint64(offset)+uint64(length) > uint64(len(data)) {
		t.Fatalf("resource extent %d+%d exceeds %d", offset, length, len(data))
	}
	return data[offset : offset+length]
}

func walkTestDirectory(t *testing.T, data []byte, offset uint32, depth int, ids [3]uint16, seen map[uint32]bool, leaves map[resourceKey]testLeaf) {
	t.Helper()
	if depth > 2 || offset%4 != 0 || seen[offset] {
		t.Fatal("resource directory depth, alignment or cycle")
	}
	seen[offset] = true
	header := testBytes(t, data, offset, 16)
	if !bytes.Equal(header[:14], make([]byte, 14)) {
		t.Fatal("resource directory must have zero metadata and no named entries")
	}
	count := uint32(binary.LittleEndian.Uint16(header[14:]))
	if count == 0 {
		t.Fatal("empty directory")
	}
	entries := testBytes(t, data, offset+16, count*8)
	var previous uint32
	for i := range count {
		entry := entries[i*8 : (i+1)*8]
		id := binary.LittleEndian.Uint32(entry)
		target := binary.LittleEndian.Uint32(entry[4:])
		if id > 65535 || i > 0 && id <= previous {
			t.Fatal("resource IDs must be sorted numeric IDs")
		}
		previous, ids[depth] = id, uint16(id)
		if depth < 2 {
			if target&0x80000000 == 0 {
				t.Fatal("expected subdirectory")
			}
			walkTestDirectory(t, data, target&0x7fffffff, depth+1, ids, seen, leaves)
			continue
		}
		readTestLeaf(t, data, target, ids, leaves)
	}
}

func readTestLeaf(t *testing.T, data []byte, target uint32, ids [3]uint16, leaves map[resourceKey]testLeaf) {
	t.Helper()
	if target&0x80000000 != 0 || target%4 != 0 {
		t.Fatal("expected aligned data entry at language level")
	}
	entry := testBytes(t, data, target, 16)
	payload, length := binary.LittleEndian.Uint32(entry), binary.LittleEndian.Uint32(entry[4:])
	if length == 0 || binary.LittleEndian.Uint32(entry[12:]) != 0 {
		t.Fatal("invalid data entry size or reserved field")
	}
	key := resourceKey{ids[0], ids[1], ids[2]}
	wantCodePage := uint32(0)
	if key.kind == 16 {
		wantCodePage = 1200
	}
	if binary.LittleEndian.Uint32(entry[8:]) != wantCodePage {
		t.Fatalf("resource %v code page differs from %d", key, wantCodePage)
	}
	if _, exists := leaves[key]; exists {
		t.Fatal("duplicate leaf")
	}
	leaves[key] = testLeaf{target, payload, testBytes(t, data, payload, length)}
}

func checkGroups(t *testing.T, leaves map[resourceKey]testLeaf) {
	t.Helper()
	for _, id := range []uint16{3, 32512} {
		data := leaves[resourceKey{14, id, 0x0409}].data
		if len(data) != 118 || !bytes.Equal(data[:6], []byte{0, 0, 1, 0, 8, 0}) {
			t.Fatalf("group %d missing eight images", id)
		}
		for i, size := range []int{16, 20, 24, 32, 40, 48, 64, 256} {
			entry := data[6+14*i : 6+14*(i+1)]
			iconID := binary.LittleEndian.Uint16(entry[12:])
			icon := leaves[resourceKey{3, iconID, 0x0409}].data
			if iconID != uint16(i+1) || entry[0] != byte(size) || entry[1] != byte(size) || entry[2] != 0 || entry[3] != 0 {
				t.Fatalf("group %d: wrong ID or dimensions for %dpx", id, size)
			}
			if binary.LittleEndian.Uint16(entry[4:]) != 1 || binary.LittleEndian.Uint16(entry[6:]) != 32 || binary.LittleEndian.Uint32(entry[8:]) != uint32(len(icon)) {
				t.Fatal("group entry planes, bit depth or byte length differs from RT_ICON")
			}
			checkTestImage(t, icon, size)
		}
	}
}

func checkTestImage(t *testing.T, data []byte, size int) {
	t.Helper()
	if size == 256 {
		if len(data) < 33 || !bytes.Equal(data[:8], []byte{137, 80, 78, 71, 13, 10, 26, 10}) || data[24] != 8 || data[25] != 6 {
			t.Fatal("256px image must be an RGBA PNG")
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
			t.Fatalf("invalid PNG: %v", err)
		}
		return
	}
	maskStride := (size + 31) / 32 * 4
	if len(data) != 40+size*size*4+size*maskStride {
		t.Fatal("DIB must contain pixels and padded AND mask")
	}
	if binary.LittleEndian.Uint32(data) != 40 || binary.LittleEndian.Uint32(data[4:]) != uint32(size) || binary.LittleEndian.Uint32(data[8:]) != uint32(size*2) || binary.LittleEndian.Uint16(data[12:]) != 1 || binary.LittleEndian.Uint16(data[14:]) != 32 || binary.LittleEndian.Uint32(data[16:]) != 0 {
		t.Fatal("DIB must be uncompressed, bottom-up, double-height and 32bpp")
	}
	for y := range size {
		for x := range size {
			alpha := data[40+(y*size+x)*4+3]
			mask := data[40+4*size*size+y*maskStride+x/8] & (0x80 >> (x % 8))
			if (mask != 0) != (alpha == 0) {
				t.Fatalf("AND mask mismatch at %d,%d", x, y)
			}
		}
	}
}

func TestGeneratedArtifactsAreCurrentAndDeterministic(t *testing.T) {
	first, err := Artifacts()
	if err != nil {
		t.Fatal(err)
	}
	second, err := Artifacts()
	if err != nil || len(second) != len(first) {
		t.Fatalf("second generation: %v", err)
	}
	for i, artifact := range first {
		if artifact.Path != second[i].Path || !bytes.Equal(artifact.Data, second[i].Data) {
			t.Fatalf("nondeterministic artifact %s", artifact.Path)
		}
		committed, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(artifact.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(committed, artifact.Data) {
			t.Errorf("stale %s; run go generate ./...", artifact.Path)
		}
	}
}
