// Package cache provides a small file-backed cache for results that are
// expensive to compute and cheap to invalidate by a version key.
package cache

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Cache contents describe the user's own repositories, so the cache is
// private to the user (and, for directories, their group).
const (
	dirPermission  os.FileMode = 0o750
	filePermission os.FileMode = 0o600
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

// NewFileCache creates a new file cache in the given subdirectory under os.UserCacheDir.
// For example, NewFileCache("allbctl", "languages") uses ~/.cache/allbctl/languages/ on Linux.
func NewFileCache(subDirs ...string) (*FileCache, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("cannot determine cache directory: %w", err)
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

	return os.WriteFile(c.pathFor(key), entryData, filePermission)
}

// pathFor returns the cache file path for a given key. The file name is a
// hex digest, so no part of the caller's key reaches the filesystem.
func (c *FileCache) pathFor(key string) string {
	hash := sha256.Sum256([]byte(key))
	filename := fmt.Sprintf("%x.json", hash[:16]) // 32 hex chars
	return filepath.Clean(filepath.Join(c.dir, filename))
}

// Dir returns the cache directory path.
func (c *FileCache) Dir() string {
	return c.dir
}
