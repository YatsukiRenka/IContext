package appinfo

import (
	"fmt"
	"regexp"
	"time"
)

var BuildID string

var buildIDPattern = regexp.MustCompile(`^[0-9]{8}\.[0-9]{6}$`)

func IsValidBuildID(value string) bool {
	if !buildIDPattern.MatchString(value) {
		return false
	}
	_, err := time.Parse("20060102.150405", value)
	return err == nil
}

func Newer(candidate, current string) bool {
	return IsValidBuildID(candidate) && IsValidBuildID(current) && candidate > current
}

func DisplayVersion() string {
	if !IsValidBuildID(BuildID) {
		return Version
	}
	// The stamp is UTC; show it in local time like every other timestamp.
	value, _ := time.Parse("20060102.150405", BuildID)
	return fmt.Sprintf("%s \u00b7 \u6784\u5efa %s", Version, value.Local().Format("2006-01-02 15:04"))
}
