package main

import (
	"context"
	"errors"

	"icontext/internal/appinfo"
	"icontext/internal/update"
)

func startUpdateHelper(executable string, manifest update.Manifest, minimized bool, dataDir string) error {
	if !appinfo.Newer(manifest.BuildID, appinfo.BuildID) {
		return errors.New("update: a newer stamped build is required")
	}
	return update.LaunchHelper(context.Background(), executable, manifest, minimized, dataDir, update.NewPlatformHelperOperations())
}

func runUpdateHelper(args []string) error {
	options, err := update.ParseHelperOptions(args)
	if err != nil {
		return err
	}
	if !appinfo.IsValidBuildID(appinfo.BuildID) || appinfo.BuildID != options.BuildID {
		return errors.New("update: helper build does not match the downloaded build")
	}
	release, err := update.AcquireInstallGuard(options.Executable)
	if err != nil {
		return err
	}
	defer release()
	return update.RunHelper(context.Background(), options, update.NewPlatformHelperOperations())
}
