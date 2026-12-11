//go:build windows

package folders

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsHiddenDirectoryAttribute(t *testing.T) {
	root := t.TempDir()
	hidden := filepath.Join(root, "hidden-project")
	visible := filepath.Join(root, ".visible-project")
	for _, path := range []string{hidden, visible} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	name, err := windows.UTF16PtrFromString(hidden)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetFileAttributes(name, windows.FILE_ATTRIBUTE_HIDDEN); err != nil {
		t.Fatal(err)
	}
	browser := New(Options{ProfilePath: root})
	listing, err := browser.ListFolder(t.Context(), root, false)
	if err != nil || len(listing.Entries) != 1 || listing.Entries[0].Path != visible {
		t.Fatalf("visible listing = %+v, %v", listing, err)
	}
	listing, err = browser.ListFolder(t.Context(), root, true)
	if err != nil || len(listing.Entries) != 2 {
		t.Fatalf("hidden listing = %+v, %v", listing, err)
	}
	entry := listing.Entries[1]
	if entry.Path != hidden || !entry.Hidden || !entry.Readable || entry.HasChildren {
		t.Fatalf("Windows attributes lost: %+v", entry)
	}
}
