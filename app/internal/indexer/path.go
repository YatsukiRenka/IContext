package indexer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func cleanPath(path, profile string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("\u8bf7\u9009\u62e9\u4ee3\u7801\u5e93\u7684\u7edd\u5bf9\u8def\u5f84\u3002")
	}
	path = filepath.Clean(path)
	if forbiddenRoot(path, profile) {
		return "", errors.New("\u8bf7\u9009\u62e9\u9879\u76ee\u6587\u4ef6\u5939\uff0c\u4e0d\u80fd\u7d22\u5f15\u78c1\u76d8\u6839\u76ee\u5f55\u6216\u7528\u6237\u4e3b\u76ee\u5f55\u3002")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", errors.New("\u6587\u4ef6\u5939\u4e0d\u5b58\u5728\u6216\u65e0\u6cd5\u8bbf\u95ee\uff0c\u8bf7\u91cd\u65b0\u9009\u62e9\u3002")
	}
	if !info.IsDir() {
		return "", errors.New("\u8bf7\u9009\u62e9\u6587\u4ef6\u5939\uff0c\u4e0d\u80fd\u7d22\u5f15\u5355\u4e2a\u6587\u4ef6\u3002")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || forbiddenRoot(resolved, profile) {
		return "", errors.New("\u65e0\u6cd5\u7d22\u5f15\u6b64\u6587\u4ef6\u5939\uff0c\u8bf7\u9009\u62e9\u78c1\u76d8\u548c\u7528\u6237\u4e3b\u76ee\u5f55\u4ee5\u4e0b\u7684\u9879\u76ee\u3002")
	}
	// Preserve the selected path identity: MCP hashes it for the collection name.
	return path, nil
}

func forbiddenRoot(path, profile string) bool {
	path = filepath.Clean(path)
	return filepath.Dir(path) == path || profile != "" && strings.EqualFold(path, filepath.Clean(profile))
}
