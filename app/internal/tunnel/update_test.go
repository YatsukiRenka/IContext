package tunnel

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"icontext/internal/update"
	"icontext/internal/updateproto"
)

func TestAuthenticatedUpdateCheckAndDownloadOverGateway(t *testing.T) {
	data := make([]byte, 2<<20)
	for index := range data {
		data[index] = byte(index * 31)
	}
	bundlePath := filepath.Join(t.TempDir(), "icontext-client.exe")
	if err := os.WriteFile(bundlePath, data, 0700); err != nil {
		t.Fatal(err)
	}
	fixture := newFixture(t, map[string]string{}, func(gateway *Gateway) {
		gateway.SetUpdateBundle(updateproto.NewBundle(bundlePath, "20261208.010204"))
	})
	session := fixture.dial(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	manifest, offered, err := update.Check(ctx, session, "20261208.010203")
	if err != nil || !offered || manifest.BuildID != "20261208.010204" || manifest.Size != int64(len(data)) {
		t.Fatalf("update check = %+v, offered=%v, err=%v", manifest, offered, err)
	}
	stage := filepath.Join(t.TempDir(), "stage.exe")
	var finalProgress int
	if err := update.Download(ctx, session, "20261208.010203", manifest, stage, func(percent int) { finalProgress = percent }); err != nil {
		t.Fatal(err)
	}
	if err := update.VerifyFile(stage, manifest); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(stage)
	if err != nil || string(got) != string(data) {
		t.Fatalf("download changed payload: %v", err)
	}
	if finalProgress != 100 {
		t.Fatalf("final progress = %d", finalProgress)
	}
	if streams := session.Streams(); streams != 0 {
		t.Fatalf("update streams leaked: %d", streams)
	}
}

func TestUpdateCheckReportsUnsupportedGateway(t *testing.T) {
	fixture := newFixture(t, map[string]string{}, nil)
	session := fixture.dial(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, offered, err := update.Check(ctx, session, "20261208.010203")
	if offered || !update.IsUnsupported(err) {
		t.Fatalf("update check = offered %v, err %v", offered, err)
	}
}

func TestUpdateRequestsNeverSelectArbitraryFiles(t *testing.T) {
	dir := t.TempDir()
	bundlePath := filepath.Join(dir, "client.exe")
	if err := os.WriteFile(bundlePath, []byte("only-bundled-client"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "private.exe"), []byte("private-file"), 0700); err != nil {
		t.Fatal(err)
	}
	fixture := newFixture(t, nil, func(gateway *Gateway) {
		gateway.SetUpdateBundle(updateproto.NewBundle(bundlePath, "20261208.010204"))
	})
	session := fixture.dial(t)
	for _, path := range []string{"/private.exe", "/../private.exe", "/%2e%2e/private.exe", "/client.exe/../private.exe", "/client.exe?file=private.exe", "/client.exe?build=20261208.010204&current=20261208.010204"} {
		status, body := updateHTTPResponse(t, session, path, "20261208.010203")
		if status != http.StatusNotFound || strings.Contains(string(body), "private-file") {
			t.Fatalf("arbitrary path %q returned %d %q", path, status, body)
		}
	}
	status, body := updateHTTPResponse(t, session, "/client.exe?build=20261208.010204&current=20261208.010203&path=../private.exe", "20261208.010203")
	if status != http.StatusOK || string(body) != "only-bundled-client" {
		t.Fatalf("fixed bundle response = %d %q", status, body)
	}
}

func TestReservedUpdateTargetCannotDialConfiguredBackend(t *testing.T) {
	backend := startTarget(t, echo)
	fixture := newFixture(t, map[string]string{"update": backend.address()}, nil)
	session := fixture.dial(t)
	if _, found := fixture.gateway.targets["update"]; found {
		t.Fatal("reserved update target remained in backend map")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	stream, err := session.OpenContext(ctx, "update")
	if err == nil {
		stream.Close()
		t.Fatal("reserved target opened configured backend")
	}
	if failure, ok := err.(*OpenError); !ok || !failure.UnknownTarget() {
		t.Fatalf("reserved target used backend: %v", err)
	}
}

func TestManifestReportsAuthenticatedClientEvenWithoutBundle(t *testing.T) {
	for _, bundled := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing_bundle", true: "available_bundle"}[bundled], func(t *testing.T) {
			testManifestBuildReport(t, bundled)
		})
	}
}

func testManifestBuildReport(t *testing.T, bundled bool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "client.exe")
	if bundled {
		if err := os.WriteFile(path, []byte("client"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	reports := make(chan [3]string, 4)
	fixture := newFixture(t, nil, func(gateway *Gateway) {
		gateway.SetUpdateBundle(updateproto.NewBundle(path, "20261208.010204"))
		gateway.SetBuildListener(func(name, current, offered string) { reports <- [3]string{name, current, offered} })
	})
	if _, err := fixture.clients.Add("other-client", strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	session := fixture.dial(t)
	for _, current := range []string{"20261208.010203", "20261208.010204", "unstamped"} {
		updateHTTPResponse(t, session, "/manifest", current)
		select {
		case report := <-reports:
			assertManifestBuildReport(t, fixture, report, current, bundled)
		case <-time.After(time.Second):
			t.Fatal("authenticated update check was not reported")
		}
	}
}

func assertManifestBuildReport(t *testing.T, fixture *fixture, report [3]string, current string, bundled bool) {
	t.Helper()
	wantCurrent, wantOffer := current, ""
	if current == "unstamped" {
		wantCurrent = ""
	}
	if bundled && current == "20261208.010203" {
		wantOffer = "20261208.010204"
	}
	if report != ([3]string{"test-client", wantCurrent, wantOffer}) {
		t.Fatalf("authenticated report = %v", report)
	}
	client, _ := fixture.clients.Lookup(fixture.fingerprint)
	other, _ := fixture.clients.Lookup(strings.Repeat("a", 64))
	if client.BuildID != wantCurrent || other.BuildID != "" {
		t.Fatalf("report attributed incorrectly: client=%q other=%q", client.BuildID, other.BuildID)
	}
}

func updateHTTPResponse(t *testing.T, session *Session, path, build string) (int, []byte) {
	t.Helper()
	stream := openStream(t, session, "update")
	defer stream.Close()
	request, err := http.NewRequest(http.MethodGet, "http://update"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-IContext-Build-ID", build)
	request.Header.Set("X-IContext-Client", "other-client")
	if err := request.Write(stream); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(stream), request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body
}
