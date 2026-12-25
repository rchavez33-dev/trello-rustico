package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxFileNameLen = 128

// FileStore provides confined, atomic binary file storage for uploaded attachments.
type FileStore interface {
	Save(name string, data []byte) error
	Read(name string) ([]byte, error)
	Open(name string) (*os.File, error)
	Delete(name string) error
	Close() error
}

// RootFileStore implements FileStore confined to a fixed uploads directory using Go 1.24 os.Root.
type RootFileStore struct {
	dir       string
	root      *os.Root
	closeOnce sync.Once
	closeErr  error
}

// NewFileStore creates dir if needed and opens an os.Root handle confined to dir.
func NewFileStore(dir string) (*RootFileStore, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil, errors.New("store: uploads dir must not be empty")
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("store: resolve uploads dir: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, fmt.Errorf("store: create uploads dir: %w", err)
	}
	root, err := os.OpenRoot(absDir)
	if err != nil {
		return nil, fmt.Errorf("store: open root %q: %w", absDir, err)
	}
	return &RootFileStore{
		dir:  absDir,
		root: root,
	}, nil
}

// validateFileName enforces strict flat-basename safety (no paths, dotfiles, NUL, or "..").
func validateFileName(name string) error {
	if name == "" || len(name) > maxFileNameLen {
		return ErrInvalidFileName
	}
	if name == "." || name == ".." || strings.Contains(name, "..") {
		return ErrInvalidFileName
	}
	if strings.ContainsAny(name, `/\`+"\x00") {
		return ErrInvalidFileName
	}
	// First byte must be ASCII alphanumeric (blocks dotfiles and .upload-*.tmp collisions).
	first := name[0]
	if !((first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z') || (first >= '0' && first <= '9')) {
		return ErrInvalidFileName
	}
	for i := 1; i < len(name); i++ {
		b := name[i]
		isAlphaNum := (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
		if !isAlphaNum && b != '.' && b != '_' && b != '-' {
			return ErrInvalidFileName
		}
	}
	if !fs.ValidPath(name) || filepath.Base(name) != name {
		return ErrInvalidFileName
	}
	return nil
}

// Save atomically writes data to name using a hidden temp file inside os.Root + same-dir POSIX rename.
func (f *RootFileStore) Save(name string, data []byte) error {
	if err := validateFileName(name); err != nil {
		return err
	}

	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return fmt.Errorf("store: generate upload temp name: %w", err)
	}
	tmpName := ".upload-" + hex.EncodeToString(rnd[:]) + ".tmp"

	tmp, err := f.root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("store: create temp upload file: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = f.root.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("store: write temp upload file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("store: sync temp upload file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: close temp upload file: %w", err)
	}

	// Go 1.24 os.Root does not expose Rename; both tmpName and name are verified flat basenames
	// inside the fixed absolute directory f.dir.
	if err := os.Rename(filepath.Join(f.dir, tmpName), filepath.Join(f.dir, name)); err != nil {
		return fmt.Errorf("store: rename upload file: %w", err)
	}
	committed = true

	if err := syncDir(f.dir); err != nil {
		return fmt.Errorf("store: sync uploads dir: %w", err)
	}
	return nil
}

// Open returns an open *os.File confined through os.Root after verifying it is a regular file.
func (f *RootFileStore) Open(name string) (*os.File, error) {
	if err := validateFileName(name); err != nil {
		return nil, err
	}
	file, err := f.root.Open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %w", ErrFileNotFound, err)
		}
		return nil, fmt.Errorf("store: open file %q: %w", name, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("store: stat file %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, ErrInvalidFileName
	}
	return file, nil
}

// Read reads the entire content of a stored regular file confined through os.Root.
func (f *RootFileStore) Read(name string) ([]byte, error) {
	file, err := f.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("store: read file %q: %w", name, err)
	}
	return data, nil
}

// Delete removes name inside os.Root. Missing files are treated as success (idempotent).
func (f *RootFileStore) Delete(name string) error {
	if err := validateFileName(name); err != nil {
		return err
	}
	err := f.root.Remove(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("store: delete file %q: %w", name, err)
	}
	return nil
}

// Close releases the underlying os.Root handle. Safe to call multiple times.
func (f *RootFileStore) Close() error {
	f.closeOnce.Do(func() {
		if f.root != nil {
			f.closeErr = f.root.Close()
		}
	})
	return f.closeErr
}
