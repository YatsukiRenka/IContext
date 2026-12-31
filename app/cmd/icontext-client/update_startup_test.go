package main

import (
	"io"
	"path/filepath"
	"reflect"
	"testing"

	"icontext/internal/appinfo"
	"icontext/internal/update"
)

func TestUpdateStartupFlagsPreserveHealthVisibilityAndData(t *testing.T) {
	stampedClient(t)
	executable := filepath.Join(t.TempDir(), "client.exe")
	want := guiOptions{dataDir: filepath.Join(filepath.Dir(executable), "custom data"), minimized: true, updatedBuild: appinfo.BuildID, updateHealth: update.Files(executable).Health, updateToken: "fake-token"}
	args := []string{"-data=" + want.dataDir, "-minimized", "-updated-build=" + want.updatedBuild, "-update-health=" + want.updateHealth, "-update-token=" + want.updateToken}
	got, err := parseGUIOptions(args, io.Discard)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("restart options = %+v %v", got, err)
	}
	if err := validateUpdateStartup(got, executable); err != nil {
		t.Fatal(err)
	}
	for _, options := range []guiOptions{
		{updateHealth: want.updateHealth, updateToken: want.updateToken},
		{updatedBuild: "20261208.052101", updateHealth: want.updateHealth, updateToken: want.updateToken},
		{updatedBuild: want.updatedBuild, updateHealth: filepath.Join(t.TempDir(), "wrong-health"), updateToken: want.updateToken},
		{updatedBuild: want.updatedBuild, updateHealth: want.updateHealth},
		{failedBuild: appinfo.BuildID},
		{updateFailure: "missing build"},
		{failedBuild: "20261208.052101", updatedBuild: want.updatedBuild, updateHealth: want.updateHealth, updateToken: want.updateToken},
	} {
		if err := validateUpdateStartup(options, executable); err == nil {
			t.Fatalf("invalid restart accepted: %+v", options)
		}
	}
	if err := validateUpdateStartup(guiOptions{failedBuild: "20261208.052101", updateFailure: "fake timeout"}, executable); err != nil {
		t.Fatalf("valid rollback rejected: %v", err)
	}
}

func TestClientShellOptionsStartupMatrix(t *testing.T) {
	stampedClient(t)
	service, _, _, _, _ := fakeClientService()
	executable := filepath.Join(t.TempDir(), "client.exe")
	health := update.Files(executable).Health
	cases := []struct {
		name      string
		opts      guiOptions
		wantHid   bool
		wantProbe bool
		wantErr   bool
	}{
		{"foreground", guiOptions{dataDir: t.TempDir()}, false, false, false},
		{"minimized", guiOptions{dataDir: t.TempDir(), minimized: true}, true, false, false},
		{"updated_foreground", guiOptions{dataDir: t.TempDir(), updatedBuild: appinfo.BuildID, updateHealth: health, updateToken: "t"}, false, false, false},
		{"updated_minimized", guiOptions{dataDir: t.TempDir(), minimized: true, updatedBuild: appinfo.BuildID, updateHealth: health, updateToken: "t"}, true, true, false},
		{"rollback_foreground", guiOptions{dataDir: t.TempDir(), failedBuild: "20261208.052101", updateFailure: "timeout"}, false, false, false},
		{"rollback_minimized", guiOptions{dataDir: t.TempDir(), minimized: true, failedBuild: "20261208.052101", updateFailure: "timeout"}, true, false, false},
		{"invalid_health", guiOptions{dataDir: t.TempDir(), minimized: true, updatedBuild: appinfo.BuildID, updateHealth: health}, false, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateUpdateStartup(tc.opts, executable)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateUpdateStartup err=%v wantErr=%t", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			shellOpts := clientShellOptions(tc.opts, service)
			if shellOpts.StartHidden != tc.wantHid || shellOpts.WarmStartHidden != tc.wantProbe {
				t.Fatalf("shellOpts = (hidden=%t probe=%t), want (%t %t)", shellOpts.StartHidden, shellOpts.WarmStartHidden, tc.wantHid, tc.wantProbe)
			}
		})
	}
}
