package applog

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const MaxSize = 5 * 1024 * 1024

type File struct {
	mu    sync.Mutex
	file  *os.File
	label string
}

func Open(path, label string) (*File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if err := Rotate(path); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	return &File{file: file, label: label}, nil
}

func Rotate(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("app log path is a directory")
	}
	if info.Size() <= MaxSize {
		return nil
	}
	if err := os.Remove(path + ".1"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(path, path+".1")
}

func (file *File) Close() error {
	file.mu.Lock()
	defer file.mu.Unlock()
	return file.file.Close()
}

func (file *File) Append(message string) {
	file.Write([]byte(message))
}

func (file *File) Write(data []byte) (int, error) {
	file.mu.Lock()
	defer file.mu.Unlock()
	message := singleLine(strings.TrimRight(string(data), "\r\n"))
	_, err := io.WriteString(file.file, time.Now().Format("2006-01-02 15:04:05.000")+" ["+file.label+"] "+message+"\n")
	if err != nil {
		return 0, err
	}
	return len(data), nil
}

func singleLine(message string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(message)
}
