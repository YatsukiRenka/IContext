package clientapp

import (
	"context"
	"path/filepath"
	"testing"

	"icontext/internal/config"
)

type folderProtector struct{}

func (folderProtector) Protect(value []byte) ([]byte, error) { return append([]byte{}, value...), nil }
func (folderProtector) Unprotect(value []byte) ([]byte, error) {
	return append([]byte{}, value...), nil
}

func TestRememberFolderPersistsWithoutRestartingRuntime(t *testing.T) {
	root := t.TempDir()
	run := &runtime{ctx: context.Background()}
	app := &App{dataDir: root, settings: config.DefaultClient(), options: Options{Protector: folderProtector{}}, run: run}
	path := filepath.Join(root, "projects")
	if err := app.RememberFolder(path); err != nil {
		t.Fatal(err)
	}
	saved, err := config.LoadClient(root, folderProtector{})
	if err != nil || saved.LastFolder != path || app.Settings().LastFolder != path || app.run != run {
		t.Fatal("last folder did not persist independently")
	}
	if err := app.RememberFolder("relative"); err == nil {
		t.Fatal("relative last folder accepted")
	}
}
