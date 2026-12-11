//go:build !windows

package config

import "errors"

func (DPAPIProtector) Protect([]byte) ([]byte, error) {
	return nil, errors.New("DPAPI is only available on Windows")
}

func (DPAPIProtector) Unprotect([]byte) ([]byte, error) {
	return nil, errors.New("DPAPI is only available on Windows")
}
