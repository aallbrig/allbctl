package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestNewFileCacheInDir(t *testing.T) {
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "test-cache")

	c, err := NewFileCacheInDir(cacheDir)
	if err != nil {
		t.Fatalf("NewFileCacheInDir failed: %v", err)
	}

	if c.dir != cacheDir {
		t.Errorf("Expected dir %s, got %s", cacheDir, c.dir)
	}

	info, err := os.Stat(cacheDir)
	if err != nil {
		t.Fatalf("Cache directory not created: %v", err)
	}
	if !info.IsDir() {
		t.Error("Cache path is not a directory")
	}
}

func TestCacheSetAndGet(t *testing.T) {
	c, err := NewFileCacheInDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	type testData struct {
		Name  string `json:"name"`
		Value int    `json:"value"`
	}

	data := testData{Name: "test", Value: 42}

	if err := c.Set("mykey", "v1", data); err != nil {
		t.Fatalf("Set failed: %v", err)
	}

	// Get with correct version
	raw, ok := c.Get("mykey", "v1")
	if !ok {
		t.Fatal("Expected cache hit")
	}

	var result testData
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if result.Name != "test" || result.Value != 42 {
		t.Errorf("Got %+v, want {Name:test Value:42}", result)
	}
}

func TestCacheMissOnVersionChange(t *testing.T) {
	c, err := NewFileCacheInDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := c.Set("key", "commit-abc", "old-data"); err != nil {
		t.Fatal(err)
	}

	// Same key, different version → miss
	_, ok := c.Get("key", "commit-def")
	if ok {
		t.Error("Expected cache miss when version changed")
	}

	// Update with new version
	if err := c.Set("key", "commit-def", "new-data"); err != nil {
		t.Fatal(err)
	}

	raw, ok := c.Get("key", "commit-def")
	if !ok {
		t.Fatal("Expected cache hit after update")
	}
	var result string
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result != "new-data" {
		t.Errorf("Got %q, want %q", result, "new-data")
	}
}

func TestCacheMissOnNonexistentKey(t *testing.T) {
	c, err := NewFileCacheInDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	_, ok := c.Get("nonexistent", "v1")
	if ok {
		t.Error("Expected cache miss for nonexistent key")
	}
}

func TestCacheMissOnCorruptedFile(t *testing.T) {
	dir := t.TempDir()
	c, err := NewFileCacheInDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Write valid entry first to get the path
	if err := c.Set("key", "v1", "data"); err != nil {
		t.Fatal(err)
	}

	// Corrupt the cache file
	path := c.pathFor("key")
	if err := os.WriteFile(path, []byte("not valid json"), 0644); err != nil {
		t.Fatal(err)
	}

	_, ok := c.Get("key", "v1")
	if ok {
		t.Error("Expected cache miss for corrupted file")
	}
}

func TestCacheDifferentKeys(t *testing.T) {
	c, err := NewFileCacheInDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err := c.Set("key1", "v1", "data1"); err != nil {
		t.Fatal(err)
	}
	if err := c.Set("key2", "v1", "data2"); err != nil {
		t.Fatal(err)
	}

	raw1, ok := c.Get("key1", "v1")
	if !ok {
		t.Fatal("Expected hit for key1")
	}
	raw2, ok := c.Get("key2", "v1")
	if !ok {
		t.Fatal("Expected hit for key2")
	}

	var d1, d2 string
	if err := json.Unmarshal(raw1, &d1); err != nil {
		t.Fatalf("Unmarshal raw1 failed: %v", err)
	}
	if err := json.Unmarshal(raw2, &d2); err != nil {
		t.Fatalf("Unmarshal raw2 failed: %v", err)
	}

	if d1 != "data1" || d2 != "data2" {
		t.Errorf("Got %q and %q, want data1 and data2", d1, d2)
	}
}

func TestCacheComplexData(t *testing.T) {
	c, err := NewFileCacheInDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	type LangInfo struct {
		Name    string `json:"name"`
		Size    int64  `json:"size"`
		Percent int    `json:"percent"`
	}

	langs := []LangInfo{
		{Name: "Go", Size: 15000, Percent: 75},
		{Name: "Python", Size: 5000, Percent: 25},
	}

	if err := c.Set("/home/user/src/myproject", "abc123def", langs); err != nil {
		t.Fatal(err)
	}

	raw, ok := c.Get("/home/user/src/myproject", "abc123def")
	if !ok {
		t.Fatal("Expected cache hit")
	}

	var result []LangInfo
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}

	if len(result) != 2 {
		t.Fatalf("Expected 2 items, got %d", len(result))
	}
	if result[0].Name != "Go" || result[0].Size != 15000 {
		t.Errorf("Unexpected first entry: %+v", result[0])
	}
}

func TestUserDir_PrefersXDGCacheHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)

	got, err := UserDir()
	if err != nil {
		t.Fatalf("UserDir() error: %v", err)
	}
	if got != dir {
		t.Errorf("UserDir() = %q, want XDG_CACHE_HOME %q", got, dir)
	}
}

func TestUserDir_IgnoresARelativeXDGCacheHome(t *testing.T) {
	// The XDG specification says a relative path is invalid and to be ignored.
	t.Setenv("XDG_CACHE_HOME", "relative/cache")

	if got, err := UserDir(); err == nil && !filepath.IsAbs(got) {
		t.Errorf("UserDir() = %q, want an absolute path or an error", got)
	}
}

func TestNewFileCache_LivesUnderTheUserCacheDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)

	c, err := NewFileCache("allbctl", "updates")
	if err != nil {
		t.Fatalf("NewFileCache() error: %v", err)
	}
	if setErr := c.Set("key", "v1", 1); setErr != nil {
		t.Fatalf("Set() error: %v", setErr)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "allbctl", "updates"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache directory holds %v (error %v), want exactly the one entry", entries, err)
	}
}

func TestCacheSet_ReplacesTheEntryAtomically(t *testing.T) {
	dir := t.TempDir()
	c, err := NewFileCacheInDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Writers standing in for separate processes (separate FileCache values
	// share no lock) race with a reader, which must only ever see a whole
	// entry.
	const writers, rounds = 8, 50
	payload := strings.Repeat("x", 4096)
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			own, openErr := NewFileCacheInDir(dir)
			if openErr != nil {
				t.Errorf("NewFileCacheInDir() error: %v", openErr)
				return
			}
			for range rounds {
				setErr := own.Set("shared", "v1", payload)
				if setErr != nil && runtime.GOOS == "windows" {
					// Windows refuses to replace a file another handle has
					// open; the entry is then simply not updated this time.
					continue
				}
				if setErr != nil {
					t.Errorf("Set() error: %v", setErr)
					return
				}
			}
		})
	}
	wg.Go(func() {
		for range writers * rounds {
			raw, readErr := os.ReadFile(c.pathFor("shared"))
			if readErr != nil {
				continue // not written yet
			}
			var entry Entry
			if decodeErr := json.Unmarshal(raw, &entry); decodeErr != nil {
				t.Errorf("read a partial entry (%d bytes): %v", len(raw), decodeErr)
				return
			}
		}
	})
	wg.Wait()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 && runtime.GOOS != "windows" {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("cache directory holds %v, want only the entry (no temporary files left behind)", names)
	}
}

func TestCacheGet_ToleratesACorruptOrTruncatedFile(t *testing.T) {
	c, err := NewFileCacheInDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	for _, corrupt := range []string{"", "{", `{"version":"v1","data":`, "\x00\x00\x00", `[1,2,3]`} {
		if err := os.WriteFile(c.pathFor("key"), []byte(corrupt), 0o600); err != nil {
			t.Fatal(err)
		}
		if raw, ok := c.Get("key", "v1"); ok {
			t.Errorf("Get() of the corrupt file %q = %s, want a miss", corrupt, raw)
		}
	}

	// And the entry can be written again afterwards.
	if err := c.Set("key", "v1", "fresh"); err != nil {
		t.Fatalf("Set() over a corrupt file: %v", err)
	}
	if _, ok := c.Get("key", "v1"); !ok {
		t.Error("Get() after rewriting a corrupt entry missed")
	}
}

func TestCacheDelete(t *testing.T) {
	c, err := NewFileCacheInDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Set("key", "v1", 1); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete("key"); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if _, ok := c.Get("key", "v1"); ok {
		t.Error("Get() after Delete() hit")
	}
	if err := c.Delete("key"); err != nil {
		t.Errorf("Delete() of a missing entry = %v, want nil", err)
	}
}
