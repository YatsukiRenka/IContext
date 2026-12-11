package applog

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

const TailLimit = 200

var timestamp = regexp.MustCompile(`[0-9]{4}[-/][0-9]{2}[-/][0-9]{2}[ T][0-9]{2}:[0-9]{2}:[0-9]{2}(?:[.][0-9]+)?`)

type tailEntry struct {
	line string
	when time.Time
}

func Tail(paths ...string) ([]string, error) {
	entries := []tailEntry{}
	for _, path := range paths {
		lines, err := TailFile(path)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			stamp := strings.NewReplacer("/", "-", "T", " ").Replace(timestamp.FindString(line))
			when, _ := time.ParseInLocation("2006-01-02 15:04:05", stamp, time.Local)
			entries = append(entries, tailEntry{line, when})
		}
	}
	sort.SliceStable(entries, func(left, right int) bool { return entries[left].when.Before(entries[right].when) })
	if len(entries) > TailLimit {
		entries = entries[len(entries)-TailLimit:]
	}
	lines := make([]string, 0, len(entries))
	for _, entry := range entries {
		lines = append(lines, entry.line)
	}
	return lines, nil
}

func TailFile(path string) ([]string, error) {
	// os.Open on Windows shares reads and writes with the active log writer.
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New("app log path is a directory")
	}
	data, err := readTail(file, info.Size())
	if err != nil {
		return nil, err
	}
	text := strings.TrimRight(strings.ToValidUTF8(string(data), "?"), "\r\n")
	if text == "" {
		return []string{}, nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > TailLimit {
		lines = lines[len(lines)-TailLimit:]
	}
	for index := range lines {
		lines[index] = strings.TrimSuffix(lines[index], "\r")
	}
	return lines, nil
}

func readTail(file *os.File, size int64) ([]byte, error) {
	window := min(size, int64(32*1024))
	for {
		data := make([]byte, window)
		count, err := file.ReadAt(data, size-window)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		data = data[:count]
		if window == size || bytes.Count(data, []byte{'\n'}) > TailLimit {
			return data, nil
		}
		window = min(size, window*2)
	}
}
