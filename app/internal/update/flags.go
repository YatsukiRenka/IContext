package update

import (
	"errors"
	"flag"
	"io"
)

func ParseHelperOptions(args []string) (HelperOptions, error) {
	flags := flag.NewFlagSet("icontext-client-update-helper", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	helper := flags.Bool("update-helper", false, "")
	var options HelperOptions
	flags.StringVar(&options.Executable, "helper-executable", "", "")
	flags.StringVar(&options.Staging, "helper-stage", "", "")
	flags.StringVar(&options.Backup, "helper-backup", "", "")
	flags.StringVar(&options.ReadyFile, "helper-ready", "", "")
	flags.StringVar(&options.HealthFile, "helper-health", "", "")
	flags.StringVar(&options.DataDir, "helper-data", "", "")
	flags.StringVar(&options.Token, "helper-token", "", "")
	flags.StringVar(&options.BuildID, "helper-build", "", "")
	flags.StringVar(&options.SHA256, "helper-sha256", "", "")
	flags.Int64Var(&options.Size, "helper-size", 0, "")
	flags.IntVar(&options.ParentPID, "helper-parent", 0, "")
	flags.BoolVar(&options.Minimized, "helper-minimized", false, "")
	if err := flags.Parse(args); err != nil {
		return options, err
	}
	if !*helper || flags.NArg() != 0 {
		return options, errors.New("update: helper mode and only helper flags are required")
	}
	return options, nil
}
