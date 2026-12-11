package folders

import (
	"io/fs"
	"path/filepath"
	"strings"
)

const (
	None            = "none"
	Indexed         = "indexed"
	Indexing        = "indexing"
	Queued          = "queued"
	Failed          = "failed"
	Incomplete      = "incomplete"
	ContainsIndexed = "contains_indexed"
	Limit           = 2000
)

type Record struct {
	Path          string `json:"path"`
	State         string `json:"state"`
	Chunks        int64  `json:"chunks"`
	ServerOnly    bool   `json:"server_only"`
	Recovered     bool   `json:"recovered"`
	CompletedHere bool   `json:"completed_here"`
}

type Entry struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	Hidden         bool   `json:"hidden"`
	Readable       bool   `json:"readable"`
	HasChildren    bool   `json:"has_children"`
	State          string `json:"state"`
	Chunks         int64  `json:"chunks"`
	ServerOnly     bool   `json:"server_only"`
	Recovered      bool   `json:"recovered"`
	CompletedHere  bool   `json:"completed_here"`
	Selectable     bool   `json:"selectable"`
	DisabledReason string `json:"disabled_reason"`
}

type Listing struct {
	Path      string  `json:"path"`
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

type Location struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

type Places struct {
	Drives      []Location `json:"drives"`
	Shortcuts   []Location `json:"shortcuts"`
	Parents     []Location `json:"parents"`
	ProfilePath string     `json:"profile_path"`
	LastPath    string     `json:"last_path"`
}

type Node struct {
	Name      string
	Directory bool
	Hidden    bool
	Reparse   bool
}

type Directory interface {
	Read(int) ([]Node, error)
	Close() error
}

func Key(value string) string {
	return strings.ToLower(strings.TrimRight(filepath.Clean(strings.ReplaceAll(value, "/", "\\")), "\\"))
}

func Ancestor(parent, child string) bool {
	return strings.HasPrefix(Key(child), Key(parent)+"\\")
}

func SelectionReason(path, profile string) string {
	clean := filepath.Clean(path)
	if filepath.Dir(clean) == clean {
		return "\u78c1\u76d8\u6839\u76ee\u5f55\u4e0d\u80fd\u7d22\u5f15\uff0c\u8bf7\u9009\u62e9\u9879\u76ee\u6587\u4ef6\u5939\u3002"
	}
	if profile != "" && Key(clean) == Key(profile) {
		return "\u7528\u6237\u4e3b\u76ee\u5f55\u4e0d\u80fd\u7d22\u5f15\uff0c\u8bf7\u9009\u62e9\u5176\u4e2d\u7684\u9879\u76ee\u6587\u4ef6\u5939\u3002"
	}
	return ""
}

func mark(path string, records []Record) Record {
	result := Record{Path: path, State: None}
	for _, record := range records {
		if Key(path) == Key(record.Path) && priority(record) >= priority(result) {
			result = record
		}
		if result.State == None && record.State == Indexed && Ancestor(path, record.Path) {
			result.State = ContainsIndexed
		}
	}
	return result
}

func priority(record Record) int {
	switch record.State {
	case Indexing:
		return 7
	case Queued:
		return 6
	case Incomplete:
		return 5
	case Failed:
		return 4
	case Indexed:
		if record.ServerOnly {
			return 2
		}
		return 3
	case ContainsIndexed:
		return 1
	}
	return 0
}

func directoryNode(entry fs.DirEntry) (Node, error) {
	info, err := entry.Info()
	if err != nil {
		return Node{}, err
	}
	return platformNode(entry.Name(), info), nil
}
