package mcpreg

import (
	"errors"
	"os/exec"
)

var ErrRuntimeNotFound = errors.New("\u672a\u627e\u5230 Node.js \u6216 npx\uff0c\u8bf7\u5b89\u88c5 Node.js \u5e76\u91cd\u542f IContext \u5ba2\u6237\u7aef\u3002")

func CheckRuntime(lookPath func(string) (string, error)) error {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	for _, name := range []string{"node", "npx"} {
		if _, err := lookPath(name); err != nil {
			return ErrRuntimeNotFound
		}
	}
	return nil
}
