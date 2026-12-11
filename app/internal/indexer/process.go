package indexer

import (
	"io"
	"sync"
)

type process struct {
	stdin      io.WriteCloser
	stdout     io.ReadCloser
	exited     chan struct{}
	stderrDone chan struct{}
	terminate  func()
	closeOnce  sync.Once
}

func (child *process) Close() {
	child.closeOnce.Do(func() {
		child.stdin.Close()
		child.terminate()
		child.stdout.Close()
		<-child.exited
		if child.stderrDone != nil {
			<-child.stderrDone
		}
	})
}

func (child *process) captureStderr(reader io.ReadCloser, writer io.Writer) {
	child.stderrDone = make(chan struct{})
	if writer == nil {
		writer = io.Discard
	}
	go func() {
		defer close(child.stderrDone)
		defer reader.Close()
		io.Copy(writer, reader)
		if flusher, ok := writer.(interface{ Flush() }); ok {
			flusher.Flush()
		}
	}()
}
