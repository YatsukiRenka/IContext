package registry

import "errors"

func ValidateName(name string) error {
	if len(name) == 0 || len(name) > 32 {
		return errors.New("registry: client name must match [A-Za-z0-9_-]{1,32}")
	}
	for index := range len(name) {
		if !nameCharacter(name[index]) {
			return errors.New("registry: client name must match [A-Za-z0-9_-]{1,32}")
		}
	}
	return nil
}

func nameCharacter(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z' ||
		value >= '0' && value <= '9' || value == '_' || value == '-'
}

func validateFingerprint(fingerprint string) error {
	if len(fingerprint) != 64 {
		return errors.New("registry: fingerprint must be 64 lowercase hexadecimal characters")
	}
	for index := range len(fingerprint) {
		value := fingerprint[index]
		if !(value >= '0' && value <= '9' || value >= 'a' && value <= 'f') {
			return errors.New("registry: fingerprint must be 64 lowercase hexadecimal characters")
		}
	}
	return nil
}
