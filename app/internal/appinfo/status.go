package appinfo

import (
	"encoding/json"
	"time"
)

const Version = "0.1.0"

type StatusService struct {
	appName string
	version string
}

type statusResult struct {
	App     string `json:"app"`
	Version string `json:"version"`
	Time    string `json:"time"`
}

func NewStatusService(appName, version string) *StatusService {
	return &StatusService{appName: appName, version: version}
}

func (s *StatusService) Status() (string, error) {
	data, err := json.Marshal(statusResult{
		App:     s.appName,
		Version: s.version,
		Time:    time.Now().UTC().Format(time.RFC3339Nano),
	})
	return string(data), err
}
