//go:build !windows

package indexer

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func startProcess(command *exec.Cmd) (*process, error) {
	if command == nil || command.Err != nil {
		return nil, errors.New("invalid MCP command")
	}
	errorOutput, stderr, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer stderr.Close()
	destination := command.Stderr
	command.Stderr = stderr
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	input, err := command.StdinPipe()
	if err != nil {
		errorOutput.Close()
		return nil, err
	}
	output, err := command.StdoutPipe()
	if err != nil {
		input.Close()
		errorOutput.Close()
		return nil, err
	}
	if err := command.Start(); err != nil {
		input.Close()
		output.Close()
		errorOutput.Close()
		return nil, err
	}
	child := &process{stdin: input, stdout: output, exited: make(chan struct{}),
		terminate: func() { syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }}
	child.captureStderr(errorOutput, destination)
	go func() { command.Wait(); close(child.exited) }()
	return child, nil
}
