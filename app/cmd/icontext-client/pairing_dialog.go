package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const maxPairingSize = 1024 * 1024

func pickPairingFile() ([]byte, error) {
	app := application.Get()
	if app == nil {
		return nil, errors.New("client: native dialog is unavailable")
	}
	dialog := app.Dialog.OpenFile().
		SetTitle("\u5bfc\u5165\u914d\u5bf9\u6587\u4ef6").
		AddFilter("IContext \u914d\u5bf9\u6587\u4ef6", "*.icontext-pair").
		AllowsOtherFileTypes(false).
		CanChooseDirectories(false)
	if window, ok := app.Window.GetByName(clientAppName); ok {
		dialog.AttachToWindow(window)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return nil, fmt.Errorf("client: open pairing dialog: %w", err)
	}
	if path == "" {
		return nil, nil
	}
	return readPairingFile(path)
}

func readPairingFile(path string) ([]byte, error) {
	if !strings.EqualFold(filepath.Ext(path), ".icontext-pair") {
		return nil, errors.New("client: choose an .icontext-pair file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("client: cannot open pairing file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPairingSize+1))
	if err != nil {
		return nil, errors.New("client: cannot read pairing file")
	}
	if len(data) == 0 || len(data) > maxPairingSize {
		return nil, errors.New("client: pairing file is empty or exceeds 1 MiB")
	}
	return data, nil
}
