package serverui

import (
	"os/exec"
	"syscall"

	"icontext/internal/atomicfile"
	"icontext/internal/winutil"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type nativeDesktop struct {
	executable string
	autostart  *winutil.Autostart
	run        func(string, ...string) error
}

func newDesktop(executable string) (*nativeDesktop, error) {
	autostart, err := winutil.NewAutostart(appName, winutil.WindowsRunKey{})
	if err != nil {
		return nil, err
	}
	return &nativeDesktop{executable: executable, autostart: autostart, run: runHiddenCommand}, nil
}

func (desktop *nativeDesktop) PairingPath(filename string) (string, error) {
	app := application.Get()
	dialog := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:    "\u4fdd\u5b58 IContext \u914d\u5bf9\u6587\u4ef6",
		Message:  "\u6587\u4ef6\u542b\u79c1\u94a5\uff0c\u8bf7\u4f7f\u7528 U \u76d8\u8f6c\u79fb\uff0c\u5bfc\u5165\u540e\u5220\u9664\u3002",
		Filename: filename, CanCreateDirectories: true,
	})
	dialog.AddFilter("IContext \u914d\u5bf9\u6587\u4ef6", "*.icontext-pair")
	if window, found := app.Window.GetByName(appName); found {
		dialog.AttachToWindow(window)
	}
	return dialog.PromptForSingleSelection()
}

func (*nativeDesktop) WritePairing(path string, data []byte) error {
	return atomicfile.Write(path, data)
}

func (desktop *nativeDesktop) AutostartEnabled() (bool, error) {
	command, err := desktop.autostart.Get()
	return command != "", err
}

func (desktop *nativeDesktop) SetAutostart(enabled bool) error {
	if enabled {
		return desktop.autostart.Enable(desktop.executable)
	}
	return desktop.autostart.Disable()
}

func (*nativeDesktop) OpenURL(url string) error {
	return application.Get().Browser.OpenURL(url)
}

func (*nativeDesktop) OpenDirectory(path string) error {
	return application.Get().Browser.OpenFile(path)
}

func runHiddenCommand(name string, args ...string) error {
	command := exec.Command(name, args...)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return command.Run()
}
