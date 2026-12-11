package server

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestServerPageEmbedsAllLocalAssetsAndBundledRuntime(t *testing.T) {
	t.Setenv("FRONTEND_DEVSERVER_URL", "")
	handler := application.BundledAssetFileServer(Assets)
	for _, path := range []string{"/", "/server.html", "/wails/runtime.js"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK || recorder.Body.Len() == 0 {
			t.Errorf("asset %s: HTTP %d, %d bytes", path, recorder.Code, recorder.Body.Len())
		}
	}
	page, err := fs.ReadFile(Assets, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{`lang="zh-CN"`, `id="root"`, `type="module"`} {
		if !strings.Contains(string(page), marker) {
			t.Errorf("server page missing %s", marker)
		}
	}
	entry := regexp.MustCompile(`src="\./([^"]+\.js)"`).FindSubmatch(page)
	if len(entry) != 2 {
		t.Fatal("server page has no built module entry")
	}
	app, err := fs.ReadFile(Assets, string(entry[1]))
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"icontext/cmd/icontext-server/serverui.Service.", "icontext/internal/gui.ThemeService.", "Dashboard", "ByName"} {
		if !strings.Contains(string(app), marker) {
			t.Errorf("server application missing %s", marker)
		}
	}
	if strings.Contains(string(app), "OpenGrafana") {
		t.Fatal("server frontend still opens Grafana")
	}
	if err := fs.WalkDir(Assets, "assets", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/"+path, nil))
		if recorder.Code != http.StatusOK || recorder.Body.Len() == 0 {
			t.Errorf("built asset %s: HTTP %d", path, recorder.Code)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
