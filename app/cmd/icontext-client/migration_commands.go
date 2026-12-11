package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"icontext/internal/mcpreg"
)

type commandMigration struct {
	runner  mcpreg.Runner
	selfPID int
}

func (system commandMigration) PortOwners(ctx context.Context, ports []int) ([]portOwner, error) {
	output, err := system.runner.Run(ctx, "netstat.exe", "-ano", "-p", "tcp")
	if err != nil {
		return nil, errors.New("cannot inspect local TCP ports")
	}
	return parsePortOwners(string(output), ports, system.selfPID), nil
}

func parsePortOwners(output string, ports []int, selfPID int) []portOwner {
	wanted := make(map[int]bool)
	for _, port := range ports {
		wanted[port] = true
	}
	owners := []portOwner{}
	seen := make(map[string]bool)
	for _, line := range strings.Split(output, "\n") {
		owner, ok := parsePortOwner(line)
		key := fmt.Sprintf("%d/%d", owner.Port, owner.PID)
		if !ok || !wanted[owner.Port] || owner.PID == selfPID || seen[key] {
			continue
		}
		seen[key] = true
		owners = append(owners, owner)
	}
	return owners
}

func parsePortOwner(line string) (portOwner, bool) {
	fields := strings.Fields(line)
	if len(fields) != 5 || !strings.EqualFold(fields[0], "TCP") || !strings.EqualFold(fields[3], "LISTENING") {
		return portOwner{}, false
	}
	host, portText, err := net.SplitHostPort(fields[1])
	if err != nil || (host != "0.0.0.0" && host != "127.0.0.1" && host != "::") {
		return portOwner{}, false
	}
	port, portErr := strconv.Atoi(portText)
	pid, pidErr := strconv.Atoi(fields[4])
	if portErr != nil || pidErr != nil || port < 1 || port > 65535 || pid <= 0 {
		return portOwner{}, false
	}
	return portOwner{Address: fields[1], Port: port, PID: pid}, true
}
