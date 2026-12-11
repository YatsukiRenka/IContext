package folders

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Options struct {
	Open        func(string) (Directory, error)
	Drives      func(context.Context) []Location
	Shortcuts   func() []Location
	Sources     func() []Record
	ProfilePath string
	Timeout     time.Duration
}

type Browser struct {
	options Options
	slots   chan struct{}
}

func New(options Options) *Browser {
	if options.Open == nil {
		options.Open = openDirectory
	}
	if options.Drives == nil {
		options.Drives = platformDrives
	}
	if options.Shortcuts == nil {
		options.Shortcuts = platformShortcuts
	}
	if options.Sources == nil {
		options.Sources = func() []Record { return nil }
	}
	if options.ProfilePath == "" {
		options.ProfilePath, _ = os.UserHomeDir()
	}
	if options.Timeout <= 0 {
		options.Timeout = 3 * time.Second
	}
	return &Browser{options: options, slots: make(chan struct{}, 4)}
}

// Filesystem calls can block in a Windows network provider. Bound both wait time and workers.
func bounded[T any](parent context.Context, browser *Browser, work func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(parent, browser.options.Timeout)
	defer cancel()
	var zero T
	select {
	case browser.slots <- struct{}{}:
	case <-ctx.Done():
		return zero, friendlyError(ctx.Err())
	}
	type outcome struct {
		value T
		err   error
	}
	ready := make(chan outcome, 1)
	go func() {
		defer func() { <-browser.slots }()
		value, err := work(ctx)
		ready <- outcome{value, err}
	}()
	select {
	case result := <-ready:
		return result.value, friendlyError(result.err)
	case <-ctx.Done():
		return zero, friendlyError(ctx.Err())
	}
}

func (browser *Browser) Locations(ctx context.Context) (Places, error) {
	return bounded(ctx, browser, func(ctx context.Context) (Places, error) {
		result := Places{Drives: browser.options.Drives(ctx), Shortcuts: browser.options.Shortcuts(), Parents: []Location{}, ProfilePath: browser.options.ProfilePath}
		seen := make(map[string]bool)
		for _, record := range browser.options.Sources() {
			if record.ServerOnly || record.State != Indexed {
				continue
			}
			parent := filepath.Dir(record.Path)
			if seen[Key(parent)] {
				continue
			}
			seen[Key(parent)] = true
			result.Parents = append(result.Parents, Location{Name: filepath.Base(parent), Path: parent, Kind: "projects"})
		}
		sort.Slice(result.Parents, func(i, j int) bool { return Key(result.Parents[i].Path) < Key(result.Parents[j].Path) })
		return result, ctx.Err()
	})
}

func (browser *Browser) ListFolder(ctx context.Context, path string, showHidden bool) (Listing, error) {
	if !filepath.IsAbs(path) {
		return Listing{}, errors.New("\u8bf7\u8f93\u5165\u6587\u4ef6\u5939\u7684\u7edd\u5bf9\u8def\u5f84\u3002")
	}
	path = filepath.Clean(path)
	return bounded(ctx, browser, func(ctx context.Context) (Listing, error) { return browser.list(ctx, path, showHidden) })
}

func (browser *Browser) list(ctx context.Context, path string, showHidden bool) (Listing, error) {
	result := Listing{Path: path, Entries: []Entry{}}
	directory, err := browser.options.Open(path)
	if err != nil {
		return result, err
	}
	defer directory.Close()
	records := browser.options.Sources()
	for ctx.Err() == nil {
		nodes, readErr := directory.Read(128)
		if err := browser.appendEntries(ctx, &result, nodes, records, showHidden); err != nil {
			return result, err
		}
		if result.Truncated || readErr == io.EOF {
			break
		}
		if readErr != nil {
			return result, readErr
		}
	}
	sort.Slice(result.Entries, func(i, j int) bool {
		left, right := strings.ToLower(result.Entries[i].Name), strings.ToLower(result.Entries[j].Name)
		if left == right {
			return result.Entries[i].Name < result.Entries[j].Name
		}
		return left < right
	})
	return result, ctx.Err()
}

func (browser *Browser) appendEntries(ctx context.Context, result *Listing, nodes []Node, records []Record, showHidden bool) error {
	for _, node := range nodes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !node.Directory || node.Hidden && !showHidden {
			continue
		}
		entry := browser.entry(ctx, filepath.Join(result.Path, node.Name), node, records)
		if node.Reparse && !entry.Readable {
			continue
		}
		if len(result.Entries) == Limit {
			result.Truncated = true
			return nil
		}
		result.Entries = append(result.Entries, entry)
	}
	return nil
}

func (browser *Browser) entry(ctx context.Context, path string, node Node, records []Record) Entry {
	state := mark(path, records)
	readable, children := browser.probe(ctx, path)
	entry := Entry{Name: node.Name, Path: path, Hidden: node.Hidden, Readable: readable, HasChildren: children, State: state.State, Chunks: state.Chunks, ServerOnly: state.ServerOnly, Recovered: state.Recovered, CompletedHere: state.CompletedHere}
	entry.DisabledReason = SelectionReason(path, browser.options.ProfilePath)
	if !readable {
		entry.DisabledReason = "\u6ca1\u6709\u6743\u9650\u8bfb\u53d6\u6b64\u6587\u4ef6\u5939\u3002"
	}
	if state.State == Queued || state.State == Indexing {
		entry.DisabledReason = "\u6b64\u6587\u4ef6\u5939\u5df2\u5728\u7d22\u5f15\u961f\u5217\u4e2d\u3002"
	}
	entry.Selectable = entry.DisabledReason == ""
	return entry
}

func (browser *Browser) probe(ctx context.Context, path string) (bool, bool) {
	directory, err := browser.options.Open(path)
	if err != nil {
		return false, false
	}
	defer directory.Close()
	for ctx.Err() == nil {
		nodes, err := directory.Read(64)
		for _, node := range nodes {
			if node.Directory {
				return true, true
			}
		}
		if err == io.EOF {
			return true, false
		}
		if err != nil {
			return false, false
		}
	}
	return false, false
}

func friendlyError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return errors.New("\u8bfb\u53d6\u6587\u4ef6\u5939\u8d85\u65f6\uff083 \u79d2\uff09\uff0c\u8bf7\u68c0\u67e5\u78c1\u76d8\u6216\u7f51\u7edc\u540e\u91cd\u8bd5\u3002")
	}
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("\u6587\u4ef6\u5939\u4e0d\u5b58\u5728\uff0c\u8bf7\u68c0\u67e5\u8def\u5f84\u3002")
	}
	if errors.Is(err, os.ErrPermission) {
		return errors.New("\u6ca1\u6709\u6743\u9650\u8bbf\u95ee\u6b64\u6587\u4ef6\u5939\u3002")
	}
	return errors.New("\u65e0\u6cd5\u8bfb\u53d6\u6b64\u6587\u4ef6\u5939\uff0c\u8bf7\u786e\u8ba4\u8def\u5f84\u662f\u6587\u4ef6\u5939\u4e14\u78c1\u76d8\u53ef\u7528\u3002")
}
