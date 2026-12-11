package atomicfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"icontext/internal/atomicfile"
)

func TestWriteReplacesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "config.json")
	for _, value := range []string{"old", "replacement"} {
		if err := atomicfile.Write(path, []byte(value)); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != value {
			t.Fatalf("read = %q, %v; want %q", got, err, value)
		}
	}
	assertNoTemporaryFiles(t, filepath.Dir(path))
}

func TestFailedReplacePreservesDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "destination")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.Write(path, []byte("new data")); err == nil {
		t.Fatal("replacing a directory succeeded")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		t.Fatalf("destination changed: %v, %v", info, err)
	}
	assertNoTemporaryFiles(t, dir)
}

func assertNoTemporaryFiles(t *testing.T, dir string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ".*.tmp"))
	if err != nil || len(files) != 0 {
		t.Fatalf("temporary files remain: %v, %v", files, err)
	}
}
