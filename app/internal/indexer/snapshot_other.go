//go:build !windows

package indexer

import "os"

func openSnapshot(path string) (*os.File, error) { return os.Open(path) }
