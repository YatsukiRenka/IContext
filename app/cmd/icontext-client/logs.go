package main

import "icontext/internal/applog"

func openClientLog(path string) (*applog.File, error) {
	return applog.Open(path, "client")
}

func tailLogFiles(paths ...string) ([]string, error) {
	return applog.Tail(paths...)
}

func tailLogFile(path string) ([]string, error) {
	return applog.TailFile(path)
}
