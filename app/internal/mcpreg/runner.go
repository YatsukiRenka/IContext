package mcpreg

import (
	"context"
	"os/exec"
	"time"
)

type CommandRunner struct{}

func (CommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.WaitDelay = 2 * time.Second
	hideCommand(command)
	return command.CombinedOutput()
}
