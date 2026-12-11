package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"icontext/internal/config"
)

type fakeMigration struct {
	owners  []portOwner
	ports   []int
	portErr error
}

func (system *fakeMigration) PortOwners(_ context.Context, ports []int) ([]portOwner, error) {
	system.ports = append([]int(nil), ports...)
	return system.owners, system.portErr
}

func TestMigrationDetectsEnabledPortConflicts(t *testing.T) {
	system := &fakeMigration{owners: []portOwner{{"127.0.0.1:19530", 19530, 42}, {"127.0.0.1:3000", 3000, 43}}}
	settings := config.DefaultClient()
	status := inspectMigration(context.Background(), system, settings)
	if !status.Checked || len(status.Conflicts) != 1 || status.Conflicts[0].Target != "milvus" || status.Conflicts[0].PID != 42 {
		t.Fatalf("migration = %+v", status)
	}
	if !reflect.DeepEqual(system.ports, []int{8081, 19530}) {
		t.Fatalf("ports = %v", system.ports)
	}
	settings.Relay.Enabled = true
	settings.Listeners["grafana"] = config.Listener{Port: 3001, Enabled: true}
	inspectMigration(context.Background(), system, settings)
	if !reflect.DeepEqual(system.ports, []int{3001, 8081, 19530, 27210}) {
		t.Fatalf("ports = %v", system.ports)
	}
}

func TestMigrationReportsPortInspectionErrors(t *testing.T) {
	system := &fakeMigration{portErr: errors.New("ports denied")}
	status := inspectMigration(context.Background(), system, config.DefaultClient())
	if !strings.Contains(status.LastError, "ports denied") {
		t.Fatalf("migration = %+v", status)
	}
}

type commandCall struct {
	name string
	args []string
}

type fakeCommandRunner struct {
	calls  []commandCall
	output string
	err    error
}

func (runner *fakeCommandRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	runner.calls = append(runner.calls, commandCall{name, append([]string(nil), args...)})
	return []byte(runner.output), runner.err
}

func TestPortOwnersIgnoreSelfAndUnrelatedAddresses(t *testing.T) {
	runner := &fakeCommandRunner{output: `
  Proto  Local Address          Foreign Address        State           PID
  TCP    0.0.0.0:19530          0.0.0.0:0              LISTENING       42
  TCP    [::]:19530             [::]:0                 LISTENING       42
  TCP    127.0.0.1:8081         0.0.0.0:0              LISTENING       99
  TCP    192.0.2.1:8081         0.0.0.0:0              LISTENING       43
  TCP    127.0.0.1:3000         0.0.0.0:0              LISTENING       44
  TCP    127.0.0.1:8081         127.0.0.1:8082         ESTABLISHED     45
  TCP    127.0.0.1:nope         0.0.0.0:0              LISTENING       46
`}
	system := commandMigration{runner: runner, selfPID: 99}
	owners, err := system.PortOwners(context.Background(), []int{19530, 8081})
	if err != nil || !reflect.DeepEqual(owners, []portOwner{{"0.0.0.0:19530", 19530, 42}}) {
		t.Fatalf("owners = %+v, %v", owners, err)
	}
	if !reflect.DeepEqual(runner.calls, []commandCall{{"netstat.exe", []string{"-ano", "-p", "tcp"}}}) {
		t.Fatalf("calls = %#v", runner.calls)
	}
}
