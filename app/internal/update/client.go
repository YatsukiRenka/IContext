package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"icontext/internal/appinfo"
	"icontext/internal/updateproto"
)

var (
	ErrUnsupported     = errors.New("update: server does not support remote updates")
	ErrInvalidManifest = errors.New("update: invalid update manifest")
	ErrSizeMismatch    = errors.New("update: downloaded file size does not match manifest")
	ErrHashMismatch    = errors.New("update: downloaded file SHA-256 does not match manifest")
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type StreamOpener interface {
	OpenContext(context.Context, string) (net.Conn, error)
}

type Manifest = updateproto.Manifest

const MaxSize = updateproto.MaxSize

const DownloadTimeout = 10 * time.Minute

type Progress func(int)

func Check(ctx context.Context, session StreamOpener, current string) (Manifest, bool, error) {
	if !appinfo.IsValidBuildID(current) {
		return Manifest{}, false, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://update/manifest", nil)
	if err != nil {
		return Manifest{}, false, err
	}
	request.Header.Set("X-IContext-Build-ID", current)
	response, err := roundTrip(ctx, session, request)
	if errors.Is(err, ErrOpenUnknownTarget) {
		return Manifest{}, false, ErrUnsupported
	}
	if err != nil {
		return Manifest{}, false, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return Manifest{}, false, ErrUnsupported
	}
	if response.StatusCode != http.StatusOK {
		return Manifest{}, false, fmt.Errorf("update: manifest request returned HTTP %d", response.StatusCode)
	}
	var manifest Manifest
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&manifest); err != nil {
		return Manifest{}, false, fmt.Errorf("update: decode manifest: %w", err)
	}
	if !ValidManifest(manifest) {
		return Manifest{}, false, ErrInvalidManifest
	}
	return manifest, appinfo.Newer(manifest.BuildID, current) && response.Header.Get("X-IContext-Offer") == manifest.BuildID, nil
}

var ErrOpenUnknownTarget = errors.New("update: gateway does not know update target")

func roundTrip(ctx context.Context, session StreamOpener, request *http.Request) (*http.Response, error) {
	stream, err := session.OpenContext(ctx, "update")
	if err != nil {
		var unknownTarget interface{ UnknownTarget() bool }
		if errors.As(err, &unknownTarget) && unknownTarget.UnknownTarget() {
			return nil, ErrOpenUnknownTarget
		}
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = stream.SetDeadline(time.Now()) })
	if deadline, found := ctx.Deadline(); found {
		if err := stream.SetDeadline(deadline); err != nil {
			stop()
			stream.Close()
			return nil, err
		}
	}
	if err := request.Write(stream); err != nil {
		stop()
		stream.Close()
		return nil, fmt.Errorf("update: write HTTP request: %w", err)
	}
	response, err := http.ReadResponse(bufio.NewReader(stream), request)
	if err != nil {
		stop()
		stream.Close()
		return nil, fmt.Errorf("update: read HTTP response: %w", err)
	}
	response.Body = &streamBody{body: response.Body, stream: stream, stop: stop}
	return response, nil
}

type streamBody struct {
	body   io.ReadCloser
	stream net.Conn
	stop   func() bool
	once   sync.Once
	err    error
}

func (body *streamBody) Read(data []byte) (int, error) { return body.body.Read(data) }

func (body *streamBody) Close() error {
	body.once.Do(func() {
		body.stop()
		streamErr := body.stream.Close()
		body.err = errors.Join(streamErr, body.body.Close())
	})
	return body.err
}

func ValidManifest(manifest Manifest) bool {
	return appinfo.IsValidBuildID(manifest.BuildID) && manifest.Size > 0 && manifest.Size <= MaxSize && digestPattern.MatchString(manifest.SHA256)
}

func Download(ctx context.Context, session StreamOpener, current string, manifest Manifest, stagePath string, progress Progress) error {
	if !ValidManifest(manifest) || !appinfo.Newer(manifest.BuildID, current) {
		return ErrInvalidManifest
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://update/client.exe?build="+url.QueryEscape(manifest.BuildID)+"&current="+url.QueryEscape(current), nil)
	if err != nil {
		return err
	}
	response, err := roundTrip(ctx, session, request)
	if errors.Is(err, ErrOpenUnknownTarget) {
		return ErrUnsupported
	}
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("update: download returned HTTP %d", response.StatusCode)
	}
	if response.Header.Get("X-IContext-Build-ID") != manifest.BuildID || response.Header.Get("X-IContext-SHA256") != manifest.SHA256 || response.ContentLength != manifest.Size {
		return ErrInvalidManifest
	}
	if err := os.MkdirAll(filepath.Dir(stagePath), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(stagePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0700)
	if err != nil {
		return fmt.Errorf("update: create staging executable: %w", err)
	}
	completed := false
	defer func() {
		if !completed {
			os.Remove(stagePath)
		}
	}()
	hash := sha256.New()
	reader := &progressReader{reader: io.LimitReader(response.Body, manifest.Size+1), total: manifest.Size, progress: progress}
	size, copyErr := io.Copy(io.MultiWriter(file, hash), reader)
	if copyErr != nil {
		file.Close()
		return fmt.Errorf("update: save staging executable: %w", copyErr)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if size != manifest.Size {
		return ErrSizeMismatch
	}
	if hex.EncodeToString(hash.Sum(nil)) != manifest.SHA256 {
		return ErrHashMismatch
	}
	if progress != nil {
		progress(100)
	}
	completed = true
	return nil
}

type progressReader struct {
	reader      io.Reader
	total, read int64
	progress    Progress
	last        int
}

func (reader *progressReader) Read(buffer []byte) (int, error) {
	n, err := reader.reader.Read(buffer)
	reader.read += int64(n)
	if reader.progress != nil && reader.total > 0 {
		percent := int(reader.read * 100 / reader.total)
		if percent != reader.last {
			reader.last = percent
			reader.progress(min(percent, 99))
		}
	}
	return n, err
}

func VerifyFile(path string, manifest Manifest) error {
	if !ValidManifest(manifest) {
		return ErrInvalidManifest
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() != manifest.Size {
		return ErrSizeMismatch
	}
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, MaxSize+1))
	if err != nil {
		return err
	}
	if size != manifest.Size {
		return ErrSizeMismatch
	}
	if hex.EncodeToString(hash.Sum(nil)) != manifest.SHA256 {
		return ErrHashMismatch
	}
	return nil
}

func CanWrite(directory string) error {
	file, err := os.CreateTemp(directory, ".icontext-update-*")
	if err != nil {
		return fmt.Errorf("update: install directory is not writable: %w", err)
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Remove(name)
}

func IsUnsupported(err error) bool {
	return err != nil && (errors.Is(err, ErrUnsupported) || errors.Is(err, ErrOpenUnknownTarget))
}

func SetDeadline(stream net.Conn, timeout time.Duration) {
	_ = stream.SetDeadline(time.Now().Add(timeout))
}
