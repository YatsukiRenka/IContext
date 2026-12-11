package winres

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"strings"
	"testing"

	"icontext/internal/appinfo"
)

func checkVersionResource(t *testing.T, data []byte, description, filename string) {
	t.Helper()
	root, err := decodeVersion(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != int(binary.LittleEndian.Uint16(data)) || root.key != "VS_VERSION_INFO" || root.kind != 0 || len(root.value) != 52 || binary.LittleEndian.Uint16(data[2:]) != 52 {
		t.Fatal("invalid VS_VERSION_INFO root header or value length")
	}
	var components [4]uint32
	for i, part := range strings.Split(appinfo.Version, ".") {
		value, err := strconv.ParseUint(part, 10, 16)
		if err != nil || i >= 4 {
			t.Fatal("app version cannot be represented by VS_FIXEDFILEINFO")
		}
		components[i] = uint32(value)
	}
	ms, ls := components[0]<<16|components[1], components[2]<<16|components[3]
	want := []uint32{0xfeef04bd, 0x00010000, ms, ls, ms, ls, 0x3f, 0, 0x00040004, 1, 0, 0, 0}
	for i, expected := range want {
		if got := binary.LittleEndian.Uint32(root.value[i*4:]); got != expected {
			t.Fatalf("fixed version field %d = %#x, want %#x", i, got, expected)
		}
	}
	table := root.child("StringFileInfo").child("040904B0")
	if len(table.children) != 6 || table.kind != 1 {
		t.Fatal("expected six strings in English/Unicode string table")
	}
	for key, expected := range map[string]string{
		"FileDescription": description, "FileVersion": appinfo.Version,
		"InternalName": filename, "OriginalFilename": filename,
		"ProductName": "IContext", "ProductVersion": appinfo.Version,
	} {
		entry := table.child(key)
		value, end, err := readUTF16(entry.value, 0)
		if err != nil || value != expected || end != len(entry.value) || entry.kind != 1 {
			t.Fatalf("%s = %q, want %q: %v", key, value, expected, err)
		}
	}
	translation := root.child("VarFileInfo").child("Translation")
	if translation.kind != 0 || len(translation.value) != 4 || binary.LittleEndian.Uint16(translation.value) != 0x0409 || binary.LittleEndian.Uint16(translation.value[2:]) != 1200 {
		t.Fatal("expected 0x0409 language and code page 1200")
	}
}

func TestVersionValidationRejectsWrongOrMissingMetadata(t *testing.T) {
	data, err := versionResource("IContext Server", "icontext-server.exe", appinfo.Version)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkVersion(data, "IContext Server", "icontext-server.exe", appinfo.Version); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ description, filename, version string }{
		{"IContext Client", "icontext-server.exe", appinfo.Version},
		{"IContext Server", "wrong.exe", appinfo.Version},
		{"IContext Server", "icontext-server.exe", "0.1.1"},
	} {
		if checkVersion(data, test.description, test.filename, test.version) == nil {
			t.Fatalf("accepted incorrect metadata %+v", test)
		}
	}
	missing := bytes.Replace(data, utf16z("FileDescription"), utf16z("FileDescriptioX"), 1)
	if checkVersion(missing, "IContext Server", "icontext-server.exe", appinfo.Version) == nil {
		t.Fatal("accepted missing FileDescription")
	}
	for _, version := range []string{"", "0.1.0.0.0", "0.1.beta", "-1.0", "65536.0"} {
		if _, err := versionResource("test", "test.exe", version); err == nil {
			t.Errorf("accepted invalid version %q", version)
		}
	}
}

func TestVersionDecoderRejectsTruncation(t *testing.T) {
	data, err := versionResource("IContext Server", "icontext-server.exe", appinfo.Version)
	if err != nil {
		t.Fatal(err)
	}
	for _, length := range []int{0, 1, 5, 6, 20, len(data) - 1} {
		if _, err := decodeVersion(data[:length]); err == nil {
			t.Errorf("accepted truncated version of length %d", length)
		}
	}
}
