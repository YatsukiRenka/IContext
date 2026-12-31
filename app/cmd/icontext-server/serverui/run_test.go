package serverui

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"icontext/internal/applog"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type unavailableConsole struct{}

func (unavailableConsole) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestServerLogWritesWhenGUIConsoleIsUnavailable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	file, err := applog.Open(path, "server")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	service, _, _, _ := testService(t)
	service.logger = newServerLogger(unavailableConsole{}, file)
	service.logPath = path
	if err := service.ServiceStartup(t.Context(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if err := service.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	view := service.Logs()
	joined := strings.Join(view.Lines, "\n")
	if view.Error != "" || strings.Count(joined, "server GUI started") != 1 || strings.Count(joined, "server GUI stopped") != 1 {
		t.Fatalf("GUI log missing app start: lines=%d error=%s", len(view.Lines), view.Error)
	}
}

func TestGUIFlagsKeepPortableDataAndMinimizedStartup(t *testing.T) {
	var output bytes.Buffer
	executable := filepath.Join(t.TempDir(), "icontext-server.exe")
	options, err := parseOptions([]string{"-minimized"}, &output, executable)
	if err != nil || !options.minimized || options.dataDir != filepath.Join(filepath.Dir(executable), "data") {
		t.Fatalf("portable launch options: %+v, %v", options, err)
	}
	directory := filepath.Join(t.TempDir(), "custom-data")
	options, err = parseOptions([]string{"-data", directory, "-headless=false"}, &output, executable)
	if err != nil || options.dataDir != directory {
		t.Fatalf("data override: %+v, %v", options, err)
	}
	if _, err := parseOptions([]string{"-help"}, &output, executable); !errors.Is(err, flag.ErrHelp) {
		t.Fatal("help did not exit before native startup")
	}
}

func TestGUIRejectsHeadlessOnlyAndUnexpectedFlags(t *testing.T) {
	var output bytes.Buffer
	for _, args := range [][]string{{"-timeout=1s"}, {"-timeout=-1s"}, {"-headless"}, {"-unknown"}, {"unexpected"}, {"-data="}} {
		if _, err := parseOptions(args, &output, "icontext-server.exe"); err == nil {
			t.Fatalf("invalid GUI arguments accepted: %v", args)
		}
	}
}

func TestServerShellOptionsKeepProbeDisabled(t *testing.T) {
	service, _, _, _ := testService(t)
	fg := shellOptions(launchOptions{dataDir: t.TempDir(), minimized: false}, service)
	if fg.StartHidden || fg.WarmStartHidden || fg.Name != appName || fg.Assets == nil {
		t.Fatalf("foreground options = %+v", fg)
	}
	bg := shellOptions(launchOptions{dataDir: t.TempDir(), minimized: true}, service)
	if !bg.StartHidden || bg.WarmStartHidden || bg.Name != appName || bg.Assets == nil {
		t.Fatalf("minimized options = %+v", bg)
	}
}
