package winres

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"icontext/internal/appinfo"
)

func TestGoLinksCommittedResourcesAndGuardRejectsMissingMetadata(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), []byte("module iconfixture\n\ngo 1.26.0\n"))
	writeTestFile(t, filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"))
	for _, app := range []struct{ name, description string }{
		{"icontext-server", "IContext Server"},
		{"icontext-client", "IContext Client"},
	} {
		object, err := os.ReadFile(filepath.Join("..", "..", "cmd", app.name, "rsrc_windows_amd64.syso"))
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(dir, "rsrc_windows_amd64.syso"), object)
		path := buildFixture(t, dir, app.name+".exe")
		if err := CheckExecutable(path, app.description, appinfo.Version); err != nil {
			t.Fatalf("linked %s: %v", app.name, err)
		}
		if CheckExecutable(path, "incorrect description", appinfo.Version) == nil || CheckExecutable(path, app.description, "99.0.0") == nil {
			t.Fatal("build guard accepted wrong description/version")
		}
		checkDamagedExecutable(t, dir, path, app.description)
	}
	if err := os.Remove(filepath.Join(dir, "rsrc_windows_amd64.syso")); err != nil {
		t.Fatal(err)
	}
	bare := buildFixture(t, dir, "bare.exe")
	if CheckExecutable(bare, "IContext Server", appinfo.Version) == nil {
		t.Fatal("build guard accepted executable linked without .syso")
	}
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func buildFixture(t *testing.T, dir, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	path := filepath.Join(dir, name)
	command := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-ldflags=-H=windowsgui", "-o", path, ".")
	command.Dir = dir
	command.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK=off")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("fixture link: %v\n%s", err, output)
	}
	return path
}

func checkDamagedExecutable(t *testing.T, dir, path, description string) {
	t.Helper()
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"group-3", "group-32512", "FileDescription"} {
		data := bytes.Clone(original)
		file, err := pe.NewFile(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		section := file.Section(".rsrc")
		if section == nil {
			t.Fatal("linked resource section missing")
		}
		raw := data[section.Offset : section.Offset+section.Size]
		damageResource(t, raw, scenario)
		caseDir := filepath.Join(dir, scenario)
		if err := os.MkdirAll(caseDir, 0700); err != nil {
			t.Fatal(err)
		}
		broken := filepath.Join(caseDir, filepath.Base(path))
		writeTestFile(t, broken, data)
		if CheckExecutable(broken, description, appinfo.Version) == nil {
			t.Fatalf("build guard accepted missing %s", scenario)
		}
	}
}

func damageResource(t *testing.T, section []byte, scenario string) {
	t.Helper()
	if scenario == "FileDescription" {
		index := bytes.Index(section, utf16z("FileDescription"))
		if index < 0 {
			t.Fatal("version key not found")
		}
		section[index] = 'X'
		return
	}
	id := uint32(3)
	if scenario == "group-32512" {
		id = 32512
	}
	typeEntry := directoryEntry(t, section, 0, 14)
	subdirectory := binary.LittleEndian.Uint32(typeEntry[4:]) & 0x7fffffff
	entry := directoryEntry(t, section, subdirectory, id)
	binary.LittleEndian.PutUint32(entry, id+1)
}

func directoryEntry(t *testing.T, data []byte, offset, id uint32) []byte {
	t.Helper()
	header := testBytes(t, data, offset, 16)
	count := uint32(binary.LittleEndian.Uint16(header[14:]))
	entries := testBytes(t, data, offset+16, count*8)
	for i := range count {
		entry := entries[i*8 : (i+1)*8]
		if binary.LittleEndian.Uint32(entry) == id {
			return entry
		}
	}
	t.Fatalf("resource ID %d missing", id)
	return nil
}
