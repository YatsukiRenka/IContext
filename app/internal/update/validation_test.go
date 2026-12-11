package update

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func updateResponse(data []byte, manifest Manifest) pipeSession {
	return pipeSession{serve: func(conn net.Conn) {
		defer conn.Close()
		request, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return
		}
		response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data)), ContentLength: manifest.Size, Request: request}
		response.Header.Set("X-IContext-Build-ID", manifest.BuildID)
		response.Header.Set("X-IContext-SHA256", manifest.SHA256)
		_ = response.Write(conn)
	}}
}

func TestDownloadRejectsCorruptionTruncationAndExcessiveSize(t *testing.T) {
	data := []byte("verified-client")
	manifest := testManifest(data, "20261208.052101")
	for _, scenario := range []string{"hash", "truncated", "oversize", "same", "older", "unstamped"} {
		t.Run(scenario, func(t *testing.T) {
			body, offered, current := bytes.Clone(data), manifest, "20261208.052100"
			switch scenario {
			case "hash":
				body[0] ^= 1
			case "truncated":
				body = body[:len(body)-1]
			case "oversize":
				offered.Size = MaxSize + 1
			case "same":
				current = offered.BuildID
			case "older":
				current = "20261208.052102"
			case "unstamped":
				current = ""
			}
			stage := filepath.Join(t.TempDir(), "staging.exe")
			err := Download(t.Context(), updateResponse(body, offered), current, offered, stage, nil)
			if err == nil {
				t.Fatal("unsafe update accepted")
			}
			if scenario == "hash" && !errors.Is(err, ErrHashMismatch) {
				t.Fatalf("hash error = %v", err)
			}
			if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("rejected staging file remains: %v", err)
			}
		})
	}
}

func TestVerifyRejectsSizeAndUnstampedManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.exe")
	if err := os.WriteFile(path, []byte("client"), 0700); err != nil {
		t.Fatal(err)
	}
	manifest := testManifest([]byte("longer-client"), "20261208.052101")
	if err := VerifyFile(path, manifest); !errors.Is(err, ErrSizeMismatch) {
		t.Fatalf("size rejection = %v", err)
	}
	manifest.BuildID = ""
	if err := VerifyFile(path, manifest); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("unstamped rejection = %v", err)
	}
}

type countingOpener struct{ calls int }

func (opener *countingOpener) OpenContext(context.Context, string) (net.Conn, error) {
	opener.calls++
	return nil, errors.New("should not open")
}

func TestCheckUnstampedBuildNeverOpensStream(t *testing.T) {
	opener := &countingOpener{}
	_, offered, err := Check(t.Context(), opener, "")
	if err != nil || offered || opener.calls != 0 {
		t.Fatalf("unstamped check = offered %v calls %d error %v", offered, opener.calls, err)
	}
}

func TestCheckComparesEvenWhenServerOfferHeaderIsWrong(t *testing.T) {
	for _, build := range []string{"20261208.052101", "20261208.052100", "20261208.052059", ""} {
		t.Run(build, func(t *testing.T) {
			manifest := testManifest([]byte("client"), build)
			payload, _ := json.Marshal(manifest)
			session := pipeSession{serve: func(conn net.Conn) {
				defer conn.Close()
				request, err := http.ReadRequest(bufio.NewReader(conn))
				if err != nil {
					return
				}
				if request.Header.Get("X-IContext-Build-ID") != "20261208.052100" {
					t.Error("current build was not reported")
				}
				response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(payload)), ContentLength: int64(len(payload))}
				response.Header.Set("X-IContext-Offer", build)
				_ = response.Write(conn)
			}}
			_, offered, err := Check(t.Context(), session, "20261208.052100")
			if offered != (build == "20261208.052101") {
				t.Fatalf("build %q offered=%v", build, offered)
			}
			if build == "" && !errors.Is(err, ErrInvalidManifest) {
				t.Fatalf("empty manifest = %v", err)
			}
			if build != "" && err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCanWriteChecksInstallFolderAndLeavesNoProbe(t *testing.T) {
	dir := t.TempDir()
	if err := CanWrite(dir); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("write probe remains: %v %v", entries, err)
	}
	file := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := CanWrite(file); err == nil {
		t.Fatal("non-writable installation location accepted")
	}
}

func TestCanceledCheckClosesItsStream(t *testing.T) {
	closed := make(chan struct{})
	session := pipeSession{serve: func(conn net.Conn) {
		defer conn.Close()
		defer close(closed)
		_, _ = http.ReadRequest(bufio.NewReader(conn))
		_, _ = conn.Read(make([]byte, 1))
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := Check(ctx, session, "20261208.052100"); err == nil {
		t.Fatal("canceled check succeeded")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("canceled stream remains open")
	}
}
