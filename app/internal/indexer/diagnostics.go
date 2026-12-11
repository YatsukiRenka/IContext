package indexer

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"icontext/internal/applog"
)

const stderrLineLimit = 64 * 1024

var processedFiles = regexp.MustCompile("\\bProcessed [0-9]+/[0-9]+ files\\b")

type diagnostics struct {
	mu         sync.Mutex
	path       string
	events     *applog.Recorder
	pending    []byte
	dropping   bool
	lines      []string
	file       *os.File
	size       int64
	warned     bool
	now        func() time.Time
	progressAt time.Time
}

func (diagnostics *diagnostics) Header(path, phase string) {
	diagnostics.mu.Lock()
	defer diagnostics.mu.Unlock()
	diagnostics.appendFile(diagnostics.events.Redact(fmt.Sprintf("job phase=%s path=%q", phase, path)))
}

func (diagnostics *diagnostics) Write(data []byte) (int, error) {
	diagnostics.mu.Lock()
	defer diagnostics.mu.Unlock()
	count := len(data)
	for len(data) > 0 {
		end := bytes.IndexByte(data, '\n')
		length := len(data)
		if end >= 0 {
			length = end
		}
		diagnostics.buffer(data[:length])
		data = data[length:]
		if end < 0 {
			break
		}
		diagnostics.flushLine()
		data = data[1:]
	}
	return count, nil
}

func (diagnostics *diagnostics) buffer(data []byte) {
	if diagnostics.dropping {
		return
	}
	if len(diagnostics.pending)+len(data) > stderrLineLimit {
		diagnostics.pending = nil
		diagnostics.dropping = true
		return
	}
	diagnostics.pending = append(diagnostics.pending, data...)
}

func (diagnostics *diagnostics) Flush() {
	diagnostics.mu.Lock()
	defer diagnostics.mu.Unlock()
	if len(diagnostics.pending) > 0 || diagnostics.dropping {
		diagnostics.flushLine()
	}
}

func (diagnostics *diagnostics) flushLine() {
	line := strings.TrimSuffix(string(diagnostics.pending), "\r")
	if diagnostics.dropping {
		line = "[stderr line omitted: exceeds 64 KiB]"
	}
	line = diagnostics.events.Redact(line)
	if processedFiles.MatchString(line) {
		diagnostics.progressAt = time.Now()
		if diagnostics.now != nil {
			diagnostics.progressAt = diagnostics.now()
		}
	}
	diagnostics.pending, diagnostics.dropping = diagnostics.pending[:0], false
	diagnostics.lines = append(diagnostics.lines, line)
	if len(diagnostics.lines) > 30 {
		diagnostics.lines = append([]string{}, diagnostics.lines[len(diagnostics.lines)-30:]...)
	}
	diagnostics.appendFile(line)
}

func (diagnostics *diagnostics) appendFile(line string) {
	if diagnostics.path == "" {
		return
	}
	if err := diagnostics.writeRecord(time.Now().Format("2006-01-02 15:04:05.000") + " [mcp-index] " + line + "\n"); err != nil && !diagnostics.warned {
		diagnostics.warned = true
		diagnostics.events.Print("MCP stderr log failed: " + err.Error())
	}
}

func (diagnostics *diagnostics) writeRecord(record string) error {
	if err := diagnostics.openFile(); err != nil {
		return err
	}
	if diagnostics.size+int64(len(record)) > applog.MaxSize {
		if err := diagnostics.rotate(); err != nil {
			return err
		}
	}
	count, err := diagnostics.file.WriteString(record)
	diagnostics.size += int64(count)
	return err
}

func (diagnostics *diagnostics) openFile() error {
	if diagnostics.file != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(diagnostics.path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(diagnostics.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}
	diagnostics.file, diagnostics.size = file, info.Size()
	return nil
}

func (diagnostics *diagnostics) rotate() error {
	if err := diagnostics.file.Close(); err != nil {
		return err
	}
	diagnostics.file = nil
	if err := os.Remove(diagnostics.path + ".1"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(diagnostics.path, diagnostics.path+".1"); err != nil {
		return err
	}
	return diagnostics.openFile()
}

func (diagnostics *diagnostics) Lines() []string {
	diagnostics.mu.Lock()
	defer diagnostics.mu.Unlock()
	return append([]string{}, diagnostics.lines...)
}

func (diagnostics *diagnostics) ProgressAt() time.Time {
	diagnostics.mu.Lock()
	defer diagnostics.mu.Unlock()
	return diagnostics.progressAt
}

func (diagnostics *diagnostics) Close() {
	diagnostics.Flush()
	diagnostics.mu.Lock()
	defer diagnostics.mu.Unlock()
	if diagnostics.file != nil {
		diagnostics.file.Close()
		diagnostics.file = nil
	}
}
