package updateproto

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"icontext/internal/appinfo"
)

const MaxSize int64 = 200 << 20

var ErrTooLarge = errors.New("update: executable exceeds 200 MB")

type Manifest struct {
	BuildID string `json:"build_id"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

type Bundle struct {
	path, buildID string
	mu            sync.Mutex
	info          os.FileInfo
	manifest      Manifest
}

func NewBundle(path, buildID string) *Bundle { return &Bundle{path: path, buildID: buildID} }

func (b *Bundle) Manifest() (Manifest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !appinfo.IsValidBuildID(b.buildID) {
		return Manifest{}, errors.New("update: server build is unstamped")
	}
	info, err := os.Stat(b.path)
	if err != nil {
		return Manifest{}, fmt.Errorf("update: stat bundled client: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Manifest{}, errors.New("update: bundled client is not a regular file")
	}
	if info.Size() <= 0 {
		return Manifest{}, errors.New("update: bundled client is empty")
	}
	if info.Size() > MaxSize {
		return Manifest{}, ErrTooLarge
	}
	if b.info != nil && os.SameFile(b.info, info) && b.manifest.Size == info.Size() && b.info.ModTime().Equal(info.ModTime()) {
		return b.manifest, nil
	}
	f, err := os.Open(b.path)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(f, MaxSize+1))
	if err != nil {
		return Manifest{}, err
	}
	if size > MaxSize {
		return Manifest{}, ErrTooLarge
	}
	after, err := os.Stat(b.path)
	if err != nil {
		return Manifest{}, err
	}
	if !os.SameFile(info, after) || size != after.Size() || !after.ModTime().Equal(info.ModTime()) {
		return Manifest{}, errors.New("update: bundled client changed during manifest")
	}
	b.info = after
	b.manifest = Manifest{BuildID: b.buildID, Size: size, SHA256: hex.EncodeToString(hash.Sum(nil))}
	return b.manifest, nil
}

func (b *Bundle) Open() (*os.File, Manifest, error) {
	m, err := b.Manifest()
	if err != nil {
		return nil, Manifest{}, err
	}
	f, err := os.Open(b.path)
	if err != nil {
		return nil, Manifest{}, err
	}
	i, err := f.Stat()
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil || b.info == nil || m != b.manifest || !os.SameFile(b.info, i) || i.Size() != m.Size || !i.ModTime().Equal(b.info.ModTime()) {
		f.Close()
		if err != nil {
			return nil, Manifest{}, err
		}
		return nil, Manifest{}, errors.New("update: bundled client changed before download")
	}
	return f, m, nil
}
