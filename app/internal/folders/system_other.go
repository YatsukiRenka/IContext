//go:build !windows

package folders

import (
	"context"
	"os"
	"strings"
)

func platformNode(name string, info os.FileInfo) Node {
	return Node{Name: name, Directory: info.IsDir(), Hidden: strings.HasPrefix(name, "."), Reparse: info.Mode()&os.ModeSymlink != 0}
}

func platformDrives(context.Context) []Location { return []Location{} }
func platformShortcuts() []Location {
	profile, _ := os.UserHomeDir()
	return []Location{{Name: "\u7528\u6237\u4e3b\u76ee\u5f55", Path: profile, Kind: "profile"}}
}
