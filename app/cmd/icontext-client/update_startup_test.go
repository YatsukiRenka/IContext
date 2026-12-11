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
