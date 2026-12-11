package gui_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"icontext/web/client"
	"icontext/web/server"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestBundledPagesAndRuntime(t *testing.T) {
	t.Setenv("FRONTEND_DEVSERVER_URL", "")
	cases := []struct {
		name   string
		assets fs.FS
	}{
		{"server", server.Assets},
		{"client", client.Assets},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			checkBundledPage(t, test.assets)
		})
	}
}

func checkBundledPage(t *testing.T, assets fs.FS) {
	t.Helper()
	handler := application.BundledAssetFileServer(assets)
	page := serveAsset(t, handler, "/")
	for _, want := range []string{`lang="zh-CN"`, `type="module"`} {
		if !strings.Contains(page.Body.String(), want) {
			t.Fatalf("embedded page missing %q", want)
		}
	}
	entries := regexp.MustCompile(`(?:src|href)="\./([^"]+\.(?:js|css))"`).FindAllStringSubmatch(page.Body.String(), -1)
	if len(entries) < 2 {
		t.Fatal("built page must embed its module and stylesheet")
	}
	for _, entry := range entries {
		serveAsset(t, handler, "/"+entry[1])
	}
	runtime := serveAsset(t, handler, "/wails/runtime.js")
	if runtime.Header().Get("Content-Type") != "application/javascript" {
		t.Fatalf("runtime content type = %q", runtime.Header().Get("Content-Type"))
	}
	if !strings.Contains(runtime.Body.String(), "ByName") {
		t.Fatal("bundled runtime does not export the call helper")
	}
}

func serveAsset(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	if response.Code != http.StatusOK || response.Body.Len() == 0 {
		t.Fatalf("asset %s: HTTP %d, %d bytes", path, response.Code, response.Body.Len())
	}
	return response
}
