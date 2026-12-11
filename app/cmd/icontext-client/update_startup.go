package main

import (
	"errors"

	"icontext/internal/appinfo"
	"icontext/internal/update"
)

func validateUpdateStartup(options guiOptions, executable string) error {
	if options.updatedBuild == "" && (options.updateHealth != "" || options.updateToken != "") {
		return errors.New("update: health options require an updated build")
	}
	if options.failedBuild == "" && options.updateFailure != "" {
		return errors.New("update: failure reason requires a failed build")
	}
	if options.updatedBuild != "" {
		if !appinfo.IsValidBuildID(appinfo.BuildID) || options.updatedBuild != appinfo.BuildID {
			return errors.New("update: helper launched unexpected build")
		}
		if options.updateHealth != update.Files(executable).Health || options.updateToken == "" {
			return errors.New("update: startup health signal is invalid")
		}
	}
	if options.failedBuild != "" && !appinfo.Newer(options.failedBuild, appinfo.BuildID) {
		return errors.New("update: failed build identity is invalid")
	}
	if options.failedBuild != "" && options.updatedBuild != "" {
		return errors.New("update: conflicting startup results")
	}
	return nil
}
