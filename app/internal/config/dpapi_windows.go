package config

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (DPAPIProtector) Protect(data []byte) ([]byte, error) {
	input, err := dataBlob(data)
	if err != nil {
		return nil, err
	}
	var output windows.DataBlob
	err = windows.CryptProtectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	runtime.KeepAlive(data)
	if err != nil {
		return nil, fmt.Errorf("DPAPI protect: %w", err)
	}
	return copyBlob(output), nil
}

func (DPAPIProtector) Unprotect(data []byte) ([]byte, error) {
	input, err := dataBlob(data)
	if err != nil {
		return nil, err
	}
	var output windows.DataBlob
	err = windows.CryptUnprotectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	runtime.KeepAlive(data)
	if err != nil {
		return nil, fmt.Errorf("DPAPI unprotect: %w", err)
	}
	return copyBlob(output), nil
}

func dataBlob(data []byte) (windows.DataBlob, error) {
	if uint64(len(data)) > math.MaxUint32 {
		return windows.DataBlob{}, errors.New("DPAPI input is too large")
	}
	pointer := unsafe.SliceData(data)
	if pointer == nil {
		// CryptProtectData requires a non-nil pointer even for an empty payload.
		pointer = new(byte)
	}
	return windows.DataBlob{Size: uint32(len(data)), Data: pointer}, nil
}

func copyBlob(blob windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(blob.Data))))
	buffer := unsafe.Slice(blob.Data, int(blob.Size))
	result := bytes.Clone(buffer)
	clear(buffer)
	return result
}
