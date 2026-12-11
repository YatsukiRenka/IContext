package tunnel

import (
	"fmt"
	"io"
	"time"

	"github.com/hashicorp/yamux"
)

const (
	StatusOK            byte = 0
	StatusUnknownTarget byte = 1
	StatusDialFailed    byte = 2

	handshakeTimeout  = 10 * time.Second
	headerTimeout     = 10 * time.Second
	targetDialTimeout = 3 * time.Second
)

type OpenError struct {
	Target string
	Status byte
}

func (err *OpenError) Error() string {
	return fmt.Sprintf("tunnel: open %q: gateway status %d", err.Target, err.Status)
}

func (err *OpenError) UnknownTarget() bool { return err.Status == StatusUnknownTarget }

func validTarget(target string) bool {
	if len(target) == 0 || len(target) > 255 {
		return false
	}
	for index := range len(target) {
		if target[index] > 127 {
			return false
		}
	}
	return true
}

func readTarget(stream *yamux.Stream, timeout time.Duration) (string, error) {
	if err := stream.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return "", err
	}
	defer stream.SetReadDeadline(time.Time{})
	var length [1]byte
	if _, err := io.ReadFull(stream, length[:]); err != nil {
		return "", err
	}
	target := make([]byte, int(length[0]))
	_, err := io.ReadFull(stream, target)
	return string(target), err
}

func muxConfig() *yamux.Config {
	config := yamux.DefaultConfig()
	config.EnableKeepAlive = true
	config.KeepAliveInterval = 15 * time.Second
	config.StreamOpenTimeout = headerTimeout
	config.LogOutput = io.Discard
	// Half-closed requests may continue receiving responses for any duration.
	config.StreamCloseTimeout = 0
	return config
}
