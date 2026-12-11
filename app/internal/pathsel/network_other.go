//go:build !windows

package pathsel

import "errors"

func NewNetworkChangeSource() (NetworkChangeSource, error) {
	return nil, errors.New("pathsel: network change notifications require Windows")
}
