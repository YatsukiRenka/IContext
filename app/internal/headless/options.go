package headless

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"icontext/internal/config"
	"icontext/internal/metrics"
)

type commonOptions struct {
	headless  bool
	minimized bool
	dataDir   string
	timeout   time.Duration
}

type serverOptions struct {
	commonOptions
	addClient      string
	out            string
	relayAddress   string
	milvusUser     string
	dashboardRange string
}

type clientOptions struct {
	commonOptions
	importFile string
}

func Requested(args []string) bool {
	requested := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		name := strings.TrimPrefix(arg, "-")
		name = strings.TrimPrefix(name, "-")
		if name == "headless" {
			requested = true
		}
		if value, found := strings.CutPrefix(name, "headless="); found {
			parsed, err := strconv.ParseBool(value)
			requested = err != nil || parsed
		}
	}
	return requested
}

func commonFlags(flags *flag.FlagSet, options *commonOptions) {
	flags.BoolVar(&options.headless, "headless", false, "Run the app core without a window")
	flags.BoolVar(&options.minimized, "minimized", false, "Start hidden in the system tray (GUI only)")
	flags.StringVar(&options.dataDir, "data", "", "Portable data directory (default: data beside the executable)")
	flags.DurationVar(&options.timeout, "timeout", 0, "Exit headless mode after this duration; 0 waits for Ctrl+C")
}

func parseServer(args []string, output io.Writer) (serverOptions, error) {
	var options serverOptions
	flags := flag.NewFlagSet("icontext-server", flag.ContinueOnError)
	flags.SetOutput(output)
	commonFlags(flags, &options.commonOptions)
	flags.StringVar(&options.addClient, "add-client", "", "Create a paired client and exit")
	flags.StringVar(&options.out, "out", "", "Pairing file path for -add-client")
	flags.StringVar(&options.relayAddress, "set-relay", "", "Set and enable the relay at addr:port")
	flags.StringVar(&options.milvusUser, "set-milvus-user", "", "Set the Milvus user")
	flags.StringVar(&options.dashboardRange, "dashboard", "", "Print one real dashboard snapshot (1h, 6h, 24h, 7d) before monitoring")
	if err := flags.Parse(args); err != nil {
		return options, err
	}
	if err := options.commonOptions.validate(flags); err != nil {
		return options, err
	}
	if (options.addClient == "") != (options.out == "") {
		return options, errors.New("-add-client and -out must be used together")
	}
	if options.relayAddress != "" {
		if err := config.ValidateAddress("relay", options.relayAddress); err != nil {
			return options, err
		}
	}
	switch options.dashboardRange {
	case "", "1h", "6h", "24h", "7d":
	default:
		return options, metrics.ErrInvalidRange
	}
	return options, nil
}

func parseClient(args []string, output io.Writer) (clientOptions, error) {
	var options clientOptions
	flags := flag.NewFlagSet("icontext-client", flag.ContinueOnError)
	flags.SetOutput(output)
	commonFlags(flags, &options.commonOptions)
	flags.StringVar(&options.importFile, "import", "", "Import a pairing file and exit")
	if err := flags.Parse(args); err != nil {
		return options, err
	}
	return options, options.commonOptions.validate(flags)
}

func (options *commonOptions) validate(flags *flag.FlagSet) error {
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if !options.headless {
		return errors.New("-headless is required")
	}
	if options.timeout < 0 {
		return errors.New("timeout cannot be negative")
	}
	if options.dataDir != "" {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	options.dataDir = filepath.Join(filepath.Dir(executable), "data")
	return nil
}

func (options commonOptions) context(parent context.Context) (context.Context, context.CancelFunc) {
	if options.timeout > 0 {
		return context.WithTimeout(parent, options.timeout)
	}
	return context.WithCancel(parent)
}

func applySecrets(relay *config.Relay, milvus *config.MilvusCredentials) {
	for name, field := range map[string]*string{
		"ICONTEXT_FRP_TOKEN":       &relay.Token,
		"ICONTEXT_FRP_SECRET":      &relay.SecretKey,
		"ICONTEXT_MILVUS_PASSWORD": &milvus.Password,
	} {
		if value, exists := os.LookupEnv(name); exists {
			*field = value
		}
	}
}
