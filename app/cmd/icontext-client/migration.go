package main

import (
	"context"
	"sort"

	"icontext/internal/config"
)

type portOwner struct {
	Address string
	Port    int
	PID     int
}

type migrationSystem interface {
	PortOwners(context.Context, []int) ([]portOwner, error)
}

type PortConflict struct {
	Target  string `json:"target"`
	Port    int    `json:"port"`
	PID     int    `json:"pid"`
	Address string `json:"address"`
}

type MigrationStatus struct {
	Checked   bool           `json:"checked"`
	Conflicts []PortConflict `json:"conflicts"`
	LastError string         `json:"last_error"`
}

func inspectMigration(ctx context.Context, system migrationSystem, settings config.Client) MigrationStatus {
	status := MigrationStatus{Checked: true, Conflicts: []PortConflict{}}
	targets := migrationPorts(settings)
	ports := make([]int, 0, len(targets))
	for port := range targets {
		ports = append(ports, port)
	}
	sort.Ints(ports)
	owners, portErr := system.PortOwners(ctx, ports)
	for _, owner := range owners {
		if target, ok := targets[owner.Port]; ok {
			status.Conflicts = append(status.Conflicts, PortConflict{target, owner.Port, owner.PID, owner.Address})
		}
	}
	if portErr != nil {
		status.LastError = "client: local port inspection failed: " + portErr.Error()
	}
	return status
}

func migrationPorts(settings config.Client) map[int]string {
	ports := make(map[int]string)
	for name, listener := range settings.Listeners {
		if listener.Enabled {
			ports[listener.Port] = name
		}
	}
	if settings.Relay.Enabled {
		ports[settings.VisitorPort] = "relay"
	}
	return ports
}
