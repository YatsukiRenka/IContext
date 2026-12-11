package updateproto

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBundleCachesManifestAndRefreshesWhenFileChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client", "icontext-client.exe")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("one"), 0700); err != nil {
		t.Fatal(err)
	}
	bundle := NewBundle(path, "20261208.052101")
	first, err := bundle.Manifest()
	if err != nil {
		t.Fatal(err)
	}
	info := bundle.info
	second, err := bundle.Manifest()
	if err != nil || first != second || bundle.info != info {
		t.Fatalf("unchanged file was not cached: %v", err)
	}
	if err := os.WriteFile(path, []byte("two"), 0700); err != nil {
		t.Fatal(err)
	}
	changed := info.ModTime().Add(time.Second)
	if err := os.Chtimes(path, changed, changed); err != nil {
		t.Fatal(err)
	}
	third, err := bundle.Manifest()
	hash := sha256.Sum256([]byte("two"))
	if err != nil || third.SHA256 != hex.EncodeToString(hash[:]) || third.SHA256 == first.SHA256 {
		t.Fatalf("changed manifest = %+v, %v", third, err)
	}
	file, offered, err := bundle.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "two" || offered != third {
		t.Fatalf("bundled payload = %q %+v %v", data, offered, err)
	}
}

func TestBundleRejectsUnstampedMissingEmptyAndOversizeFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client.exe")
	if err := os.WriteFile(path, []byte("client"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBundle(path, "").Manifest(); err == nil {
		t.Fatal("unstamped server offered update")
	}
	if _, err := NewBundle(dir, "20261208.052101").Manifest(); err == nil {
		t.Fatal("directory offered as executable")
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBundle(path, "20261208.052101").Manifest(); err == nil {
		t.Fatal("empty file offered")
	}
	if err := os.Truncate(path, MaxSize+1); err != nil {
		t.Fatal(err)
	}
	if _, err := NewBundle(path, "20261208.052101").Manifest(); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("size cap = %v", err)
	}
	if _, err := NewBundle(filepath.Join(dir, "missing.exe"), "20261208.052101").Manifest(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file = %v", err)
	}
}
