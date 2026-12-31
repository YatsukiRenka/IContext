package main

import (
	"context"
	"fmt"
	"sort"
	"time"

	"icontext/internal/clientapp"
	"icontext/internal/config"
)

const (
	migrationInspectTimeout  = 10 * time.Second
	migrationCleanCooldown   = 5 * time.Minute
	migrationProblemCooldown = 60 * time.Second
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
	status, _ := inspectMigrationAttempt(ctx, system, settings, 0)
	return status
}

func inspectMigrationAttempt(ctx context.Context, system migrationSystem, settings config.Client, extraPort int) (MigrationStatus, []portOwner) {
	status := MigrationStatus{Checked: true, Conflicts: []PortConflict{}}
	targets := migrationPorts(settings)
	ports := make([]int, 0, len(targets)+1)
	for port := range targets {
		ports = append(ports, port)
	}
	if _, exists := targets[extraPort]; extraPort > 0 && !exists {
		ports = append(ports, extraPort)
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
	return status, owners
}

func migrationCooldown(status MigrationStatus) time.Duration {
	if len(status.Conflicts) > 0 || status.LastError != "" {
		return migrationProblemCooldown
	}
	return migrationCleanCooldown
}

func ownerPIDForPort(owners []portOwner, port int) int {
	for _, owner := range owners {
		if owner.Port == port && owner.PID > 0 {
			return owner.PID
		}
	}
	return 0
}

func annotateBindError(err error, bindErr *clientapp.ListenerBindError, owners []portOwner) error {
	if err == nil || bindErr == nil {
		return err
	}
	pid := ownerPIDForPort(owners, bindErr.Port)
	if pid <= 0 {
		return err
	}
	return fmt.Errorf("%w (local TCP port %d is used by process %d)", err, bindErr.Port, pid)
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
