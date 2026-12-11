package relay

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"icontext/internal/applog"

	frplog "github.com/fatedier/frp/pkg/util/log"
	"github.com/fatedier/golib/log"
)

type logSink struct {
	writer *log.RotateFileWriter
	run    *run
}

func LogTransitions(recorder *applog.Recorder) func(Status) {
	return func(status Status) {
		login := "relay logged out"
		if status.Running && status.LoggedIn {
			login = "relay logged in"
		}
		recorder.Change("relay/login", login, login)
		lastError := relayError(status.LastError)
		message := ""
		if lastError != "" {
			message = "relay error: " + lastError
		}
		recorder.Change("relay/error", lastError, message)
	}
}

func relayError(message string) string {
	start := strings.Index(message, "[icontext-relay-")
	if start < 0 {
		return message
	}
	end := strings.IndexByte(message[start:], ']')
	if end < 0 {
		return message
	}
	return strings.TrimSpace(message[start+end+1:])
}

type logRouter struct {
	mu    sync.Mutex
	next  uint64
	sinks map[string]logSink
}

var relayLogs = &logRouter{sinks: make(map[string]logSink)}

func init() {
	// frp has one global logger. Install once, then route by per-service prefixes.
	frplog.Logger = frplog.Logger.WithOptions(log.WithOutput(relayLogs))
}

func (router *logRouter) register(path string, run *run) (string, func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", nil, err
	}
	if err := applog.Rotate(path); err != nil {
		return "", nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return "", nil, err
	}
	if err := file.Close(); err != nil {
		return "", nil, err
	}
	writer := log.NewRotateFileWriter(log.RotateFileConfig{FileName: path, Mode: log.RotateFileModeDaily, MaxDays: 7})
	stopRotation := rotateDaily(writer)
	router.mu.Lock()
	router.next++
	marker := fmt.Sprintf("icontext-relay-%d", router.next)
	router.sinks[marker] = logSink{writer: writer, run: run}
	router.mu.Unlock()
	release := func() {
		router.mu.Lock()
		defer router.mu.Unlock()
		delete(router.sinks, marker)
		stopRotation()
		writer.Close()
	}
	return marker, release, nil
}

func rotateDaily(writer *log.RotateFileWriter) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			now := time.Now()
			next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
			timer := time.NewTimer(time.Until(next))
			select {
			case <-stop:
				timer.Stop()
				return
			case <-timer.C:
				writer.Rotate()
			}
		}
	}()
	// Join our timer before closing the writer; its built-in timer has no join.
	return func() { close(stop); <-done }
}

func (router *logRouter) Write(data []byte) (int, error) {
	return router.WriteLog(data, log.InfoLevel, time.Now())
}

func (router *logRouter) WriteLog(data []byte, level log.Level, when time.Time) (int, error) {
	router.mu.Lock()
	defer router.mu.Unlock()
	line := string(data)
	tagged := strings.Contains(line, "[icontext-relay-")
	for marker, sink := range router.sinks {
		if !tagged || strings.Contains(line, "["+marker+"]") {
			sink.write(line, level, tagged)
		}
	}
	return len(data), nil
}

func (sink logSink) write(line string, level log.Level, observe bool) {
	safeLine := sink.run.redact(line)
	sink.run.mu.Lock()
	defer sink.run.mu.Unlock()
	if observe {
		sink.run.observe(line, level)
	}
	if _, err := sink.writer.Write([]byte(safeLine)); err != nil {
		sink.run.status.LastError = "relay: write log: " + err.Error()
	}
	sink.run.notify()
}

func (run *run) observe(line string, level log.Level) {
	switch {
	case strings.Contains(line, "login to server success"):
		run.status.LoggedIn, run.status.LoginKnown = true, true
		run.status.LastError = ""
	case strings.Contains(line, "connect to server error"):
		run.status.LoggedIn, run.status.LoginKnown = false, true
	}
	if level >= log.WarnLevel {
		run.status.LastError = strings.TrimSpace(run.redact(line))
	}
}

func (run *run) redact(text string) string {
	for _, secret := range []string{run.settings.relay.Token, run.settings.relay.SecretKey} {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	return text
}
