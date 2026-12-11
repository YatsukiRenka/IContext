package applog

import (
	"slices"
	"strings"
	"sync"
)

type Recorder struct {
	mu      sync.Mutex
	states  map[string]string
	output  func(string)
	secrets Redactor
}

func NewRecorder(output func(string)) *Recorder {
	return &Recorder{states: make(map[string]string), output: output}
}

func (recorder *Recorder) Remember(secrets ...string) {
	recorder.secrets.Remember(secrets...)
}

func (recorder *Recorder) Redact(message string) string {
	return recorder.secrets.Redact(message)
}

func (recorder *Recorder) Print(message string) {
	if recorder.output != nil {
		recorder.output(singleLine(recorder.secrets.Redact(message)))
	}
}

func (recorder *Recorder) Change(key, state, message string) bool {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if previous, known := recorder.states[key]; known && previous == state {
		return false
	}
	recorder.states[key] = state
	if message != "" {
		recorder.Print(message)
	}
	return true
}

type Redactor struct {
	mu      sync.RWMutex
	secrets []string
}

func (redactor *Redactor) Remember(values ...string) {
	redactor.mu.Lock()
	defer redactor.mu.Unlock()
	for _, value := range values {
		redactor.add(value)
		if strings.Contains(value, "-----BEGIN ") {
			redactor.addPEMLines(value)
		}
	}
	slices.SortFunc(redactor.secrets, func(left, right string) int { return len(right) - len(left) })
}

func (redactor *Redactor) add(value string) {
	if value != "" && !slices.Contains(redactor.secrets, value) {
		redactor.secrets = append(redactor.secrets, value)
	}
}

func (redactor *Redactor) addPEMLines(value string) {
	for _, line := range strings.Split(value, "\n") {
		redactor.add(strings.TrimSpace(line))
	}
}

func (redactor *Redactor) Redact(message string) string {
	redactor.mu.RLock()
	defer redactor.mu.RUnlock()
	for _, secret := range redactor.secrets {
		message = strings.ReplaceAll(message, secret, "[redacted]")
	}
	return message
}
