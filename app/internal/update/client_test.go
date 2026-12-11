package update

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type pipeSession struct {
	serve func(net.Conn)
}

func (session pipeSession) OpenContext(context.Context, string) (net.Conn, error) {
	client, server := net.Pipe()
	go session.serve(server)
	return client, nil
}

func testManifest(data []byte, build string) Manifest {
	hash := sha256.Sum256(data)
	return Manifest{BuildID: build, Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:])}
}

func TestDownloadVerifiesAndCleansStaging(t *testing.T) {
	data := []byte("portable client bytes")
	manifest := testManifest(data, "20261208.010203")
	serve := func(conn net.Conn) {
		defer conn.Close()
		request, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return
		}
		response := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data)), Request: request}
		response.Header.Set("X-IContext-Build-ID", manifest.BuildID)
		response.Header.Set("X-IContext-SHA256", manifest.SHA256)
		_ = response.Write(conn)
	}
	path := filepath.Join(t.TempDir(), "client.exe")
	if err := Download(context.Background(), pipeSession{serve: serve}, "20261208.010202", manifest, path, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(data) {
		t.Fatalf("staged data = %q, err=%v", got, err)
	}
	bad := testManifest([]byte("different"), manifest.BuildID)
	if err := Download(context.Background(), pipeSession{serve: serve}, "20261208.010202", bad, filepath.Join(t.TempDir(), "bad.exe"), nil); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("invalid manifest error = %v", err)
	}
}

func TestVerifyFileRejectsSizeAndHash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.exe")
	data := []byte("client")
	if err := os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := testManifest(data, "20261208.010203")
	if err := VerifyFile(path, manifest); err != nil {
		t.Fatal(err)
	}
	manifest.SHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if !errors.Is(VerifyFile(path, manifest), ErrHashMismatch) {
		t.Fatal("hash mismatch accepted")
	}
}

func TestWaitSignalHonorsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := WaitSignal(ctx, filepath.Join(t.TempDir(), "missing"), "token", time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitSignal error = %v", err)
	}
}
