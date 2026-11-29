// Package cache provides a small file-backed cache for results that are
// expensive to compute and cheap to invalidate by a version key.
package cache

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// Cache contents describe the user's own repositories, so the cache is
// private to the user (and, for directories, their group).
const (
	dirPermission os.FileMode = 0o750
)

// FileCache provides a file-based cache using os.UserCacheDir for OS-agnostic storage.
// Each entry is a JSON file keyed by a hash of the cache key.
type FileCache struct {
	dir string
	mu  sync.Mutex
}

// Entry wraps a cached value with a version key for invalidation.
type Entry struct {
	Version string          `json:"version"`
	Data    json.RawMessage `json:"data"`
}

// xdgCacheHomeEnv overrides the cache location on every operating system.
const xdgCacheHomeEnv = "XDG_CACHE_HOME"

// UserDir returns the directory the user's caches live in: $XDG_CACHE_HOME
// when it names an absolute path, on every operating system, and otherwise
// os.UserCacheDir (~/.cache, ~/Library/Caches, %LocalAppData%).
func UserDir() (string, error) {
	if dir := os.Getenv(xdgCacheHomeEnv); filepath.IsAbs(dir) {
		return filepath.Clean(dir), nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine cache directory: %w", err)
	}
	if !filepath.IsAbs(base) {
		// os.UserCacheDir passes a relative $XDG_CACHE_HOME through.
		return "", fmt.Errorf("cache directory %q is not an absolute path", base)
	}
	return base, nil
}

// NewFileCache creates a new file cache in the given subdirectory under UserDir.
// For example, NewFileCache("allbctl", "languages") uses ~/.cache/allbctl/languages/ on Linux.
func NewFileCache(subDirs ...string) (*FileCache, error) {
	base, err := UserDir()
	if err != nil {
		return nil, err
	}

	parts := append([]string{base}, subDirs...)
	return NewFileCacheInDir(filepath.Join(parts...))
}

// NewFileCacheInDir creates a file cache in an explicit directory.
// Useful for testing.
func NewFileCacheInDir(dir string) (*FileCache, error) {
	if err := os.MkdirAll(dir, dirPermission); err != nil {
		return nil, fmt.Errorf("cannot create cache directory %s: %w", dir, err)
	}
	return &FileCache{dir: dir}, nil
}

// Get retrieves a cached value. Returns the data and true if a valid entry
// exists with a matching version; otherwise returns nil and false.
func (c *FileCache) Get(key, version string) (json.RawMessage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	data, err := os.ReadFile(c.pathFor(key))
	if err != nil {
		return nil, false
	}

	var entry Entry
	if err := json.Unmarshal(data, &entry); err != nil {
		return nil, false
	}

	if entry.Version != version {
		return nil, false
	}

	return entry.Data, true
}

// Set stores a value in the cache with the given version key.
func (c *FileCache) Set(key, version string, data any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	jsonData, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("cannot marshal cache data: %w", err)
	}

	entry := Entry{
		Version: version,
		Data:    jsonData,
	}

	entryData, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("cannot marshal cache entry: %w", err)
	}

	return writeFileAtomically(c.pathFor(key), entryData)
}

// Delete removes the entry for key. Deleting an entry that does not exist
// is not an error.
func (c *FileCache) Delete(key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := os.Remove(c.pathFor(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("cannot remove cache entry: %w", err)
	}
	return nil
}

// writeFileAtomically replaces path with data in one step: the data is
// written to a temporary file next to it, which is then renamed over it.
// Another allbctl running at the same time therefore reads either the old
// entry or the new one, never half of one. os.CreateTemp creates the file
// readable by its owner only.
func writeFileAtomically(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("cannot create temporary cache file: %w", err)
	}

	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return errors.Join(fmt.Errorf("cannot write cache entry: %w", err), removeIfPresent(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("cannot replace cache entry: %w", err), removeIfPresent(tmp.Name()))
	}
	return nil
}

// removeIfPresent removes a leftover temporary file.
func removeIfPresent(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// pathFor returns the cache file path for a given key. The file name is a
// hex digest, so no part of the caller's key reaches the filesystem.
func (c *FileCache) pathFor(key string) string {
	hash := sha256.Sum256([]byte(key))
	filename := fmt.Sprintf("%x.json", hash[:16]) // 32 hex chars
	return filepath.Clean(filepath.Join(c.dir, filename))
}
