package folders

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type memoryDirectory struct {
	nodes   []Node
	offset  int
	readErr error
	reads   *int
}

func (directory *memoryDirectory) Read(count int) ([]Node, error) {
	if directory.reads != nil {
		*directory.reads++
	}
	if directory.readErr != nil {
		return nil, directory.readErr
	}
	if directory.offset == len(directory.nodes) {
		return nil, io.EOF
	}
	end := min(directory.offset+count, len(directory.nodes))
	result := directory.nodes[directory.offset:end]
	directory.offset = end
	return result, nil
}
func (*memoryDirectory) Close() error { return nil }

func memoryBrowser(root string, nodes []Node, records []Record) *Browser {
	return New(Options{ProfilePath: filepath.Join(root, "profile"), Sources: func() []Record { return records },
		Open: func(path string) (Directory, error) {
			if path == root {
				return &memoryDirectory{nodes: nodes}, nil
			}
			if strings.HasSuffix(path, "junction") {
				return nil, os.ErrPermission
			}
			return &memoryDirectory{}, nil
		}})
}

func TestListingOrderHiddenAndUnreadableReparse(t *testing.T) {
	root := t.TempDir()
	browser := memoryBrowser(root, []Node{
		{Name: "zeta", Directory: true}, {Name: "Beta", Directory: true}, {Name: "alpha", Directory: true},
		{Name: "hidden", Directory: true, Hidden: true}, {Name: "junction", Directory: true, Reparse: true}, {Name: "file.txt"},
	}, nil)
	listing, err := browser.ListFolder(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range listing.Entries {
		names = append(names, entry.Name)
		if !entry.Readable {
			t.Fatal("unreadable junction escaped")
		}
	}
	if !reflect.DeepEqual(names, []string{"alpha", "Beta", "zeta"}) || listing.Truncated {
		t.Fatalf("listing = %+v", listing)
	}
	listing, err = browser.ListFolder(t.Context(), root, true)
	if err != nil || len(listing.Entries) != 4 || !listing.Entries[2].Hidden {
		t.Fatalf("hidden listing = %+v, %v", listing, err)
	}
}

func TestListingTruncation(t *testing.T) {
	root := t.TempDir()
	nodes := make([]Node, Limit+10)
	for i := range nodes {
		nodes[i] = Node{Name: fmt.Sprintf("project-%04d", i), Directory: true}
	}
	listing, err := memoryBrowser(root, nodes, nil).ListFolder(t.Context(), root, false)
	if err != nil || len(listing.Entries) != Limit || !listing.Truncated {
		t.Fatalf("truncation = %d, %v, %v", len(listing.Entries), listing.Truncated, err)
	}
	nodes = nodes[:Limit]
	listing, err = memoryBrowser(root, nodes, nil).ListFolder(t.Context(), root, false)
	if err != nil || listing.Truncated {
		t.Fatal("exact limit marked truncated")
	}
}

func TestProbeStopsAtFirstSubfolder(t *testing.T) {
	reads := 0
	browser := New(Options{Open: func(string) (Directory, error) {
		return &memoryDirectory{nodes: []Node{{Name: "child", Directory: true}, {Name: "later", Directory: true}}, reads: &reads}, nil
	}})
	readable, children := browser.probe(t.Context(), "fake")
	if !readable || !children || reads != 1 {
		t.Fatalf("probe = %v %v, reads=%d", readable, children, reads)
	}
}

func TestListingErrorsAndTimeout(t *testing.T) {
	root := t.TempDir()
	for _, test := range []struct {
		err  error
		text string
	}{{os.ErrNotExist, "\u4e0d\u5b58\u5728"}, {os.ErrPermission, "\u6743\u9650"}, {errors.New("fake provider error"), "\u65e0\u6cd5\u8bfb\u53d6"}} {
		browser := New(Options{Open: func(string) (Directory, error) { return nil, test.err }})
		_, err := browser.ListFolder(t.Context(), root, false)
		if err == nil || !strings.Contains(err.Error(), test.text) {
			t.Fatalf("error = %v", err)
		}
	}
	release := make(chan struct{})
	defer close(release)
	browser := New(Options{Timeout: 20 * time.Millisecond, Open: func(string) (Directory, error) { <-release; return &memoryDirectory{}, nil }})
	start := time.Now()
	for i := 0; i < 5; i++ {
		_, err := browser.ListFolder(t.Context(), root, false)
		if err == nil || !strings.Contains(err.Error(), "\u8d85\u65f6") {
			t.Fatalf("timeout = %v", err)
		}
	}
	if time.Since(start) > time.Second {
		t.Fatal("blocked filesystem hung the caller")
	}
	if len(browser.slots) != 4 {
		t.Fatal("blocked workers were not bounded")
	}
}

func TestStateMarkingWindowsPathIdentity(t *testing.T) {
	records := []Record{
		{Path: "D:\\Work\\Indexed\\", State: Indexed, Chunks: 24},
		{Path: "D:\\Work\\group\\child", State: Indexed},
		{Path: "D:\\Work\\remote", State: Indexed, Chunks: 80, ServerOnly: true},
		{Path: "D:\\Work\\running", State: Indexing}, {Path: "D:\\Work\\waiting", State: Queued}, {Path: "D:\\Work\\broken", State: Failed},
	}
	for _, test := range []struct {
		path, state string
		remote      bool
		chunks      int64
	}{
		{"d:/work/INDEXED/.", Indexed, false, 24}, {"D:\\Work\\group\\", ContainsIndexed, false, 0},
		{"D:\\Work\\remote", Indexed, true, 80}, {"D:\\Work\\running", Indexing, false, 0},
		{"D:\\Work\\waiting", Queued, false, 0}, {"D:\\Work\\broken", Failed, false, 0}, {"D:\\Work\\ind", None, false, 0},
	} {
		state := mark(test.path, records)
		if state.State != test.state || state.ServerOnly != test.remote || state.Chunks != test.chunks {
			t.Fatalf("mark %s = %+v", test.path, state)
		}
	}
	records = append(records, Record{Path: "d:\\work\\remote\\", State: Indexed, Chunks: 42})
	if state := mark("D:\\Work\\REMOTE", records); state.ServerOnly || state.Chunks != 42 {
		t.Fatalf("local record lost to server: %+v", state)
	}
}

func TestLocationsDeduplicateLocalParents(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "Work")
	browser := New(Options{ProfilePath: root, Drives: func(context.Context) []Location {
		return []Location{{Name: "Fake", Path: "D:\\", Kind: "fixed", Free: 10, Total: 20}}
	},
		Shortcuts: func() []Location { return []Location{{Name: "Profile", Path: root, Kind: "profile"}} },
		Sources: func() []Record {
			return []Record{{Path: filepath.Join(parent, "one"), State: Indexed}, {Path: filepath.Join(strings.ToUpper(parent), "two"), State: Indexed}, {Path: filepath.Join(root, "remote", "project"), State: Indexed, ServerOnly: true}}
		}})
	places, err := browser.Locations(t.Context())
	if err != nil || len(places.Parents) != 1 || places.Parents[0].Path != parent || len(places.Drives) != 1 || len(places.Shortcuts) != 1 {
		t.Fatalf("places = %+v, %v", places, err)
	}
	if SelectionReason(root, root) == "" || SelectionReason(filepath.VolumeName(root)+string(filepath.Separator), root) == "" {
		t.Fatal("root was selectable")
	}
}
