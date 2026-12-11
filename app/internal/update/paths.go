package update

import "path/filepath"

type InstallFiles struct {
	Executable, Staging, Candidate, Backup, Ready, Health string
}

func Files(executable string) InstallFiles {
	executable = filepath.Clean(executable)
	return InstallFiles{
		Executable: executable,
		Staging:    executable + ".update-staging.exe",
		Candidate:  executable + ".update-install.exe",
		Backup:     executable + ".update-backup.exe",
		Ready:      executable + ".update-helper-ready",
		Health:     executable + ".update-health",
	}
}
