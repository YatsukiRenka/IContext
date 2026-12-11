//go:build !windows

package mcpreg

import "os/exec"

func hideCommand(*exec.Cmd) {}
