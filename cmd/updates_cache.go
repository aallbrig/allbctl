package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aallbrig/allbctl/pkg/cache"
	"github.com/aallbrig/allbctl/pkg/redact"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// "Is anything newer available?" is asked of package managers and release
// feeds, most of them over the network, and the answer changes far less
// often than `allbctl status` is run. So the answers are kept on disk, in
// the user's cache directory, and served from there until they are too old.
const (
	// outdatedCountTTL is how long a package manager's count of outdated
	// packages is served from the cache.
	outdatedCountTTL = 6 * time.Hour
	// latestVersionTTL is how long the newest upstream release of a tool is
	// served from the cache.
	latestVersionTTL = 24 * time.Hour
	// failedAnswerTTL is how long a failed check is remembered, so that a
	// dead release feed or an unreachable network is not asked again by
	// every run. It is short: the failure may be temporary.
	failedAnswerTTL = time.Hour

	answerKindOutdatedCount = "outdated-count"
	answerKindLatestVersion = "latest-version"

	// latestVersionFormat is the version key of cached upstream releases.
	// The newest release does not depend on the version that is installed:
	// that comparison is made afresh on every run.
	latestVersionFormat = "v1"

	refreshFlagName = "refresh"
)

// Debug log records of the answer cache; --debug shows which answers were
// served from the cache, how old they were, and which were asked for.
const (
	answerCacheHitMessage         = "update-cache.hit"
	answerCacheMissMessage        = "update-cache.miss"
	answerCacheWriteFailedMessage = "update-cache.write-failed"
)

// Why an answer was not served from the cache.
const (
	missRefreshRequested = "refresh requested"
	missNotCached        = "not cached, unreadable, or the tool changed"
	missExpired          = "expired"
)

// refreshUpdates is --refresh: ignore every cached answer and ask again.
var refreshUpdates bool

// cachedAnswer is what is stored for one question.
type cachedAnswer[T any] struct {
	// CheckedAt is when the answer was obtained.
	CheckedAt time.Time `json:"checkedAt"`
	Value     T         `json:"value"`
	// Failure is why the check failed; "" for an answer.
	Failure string `json:"failure"`
}

// answerQuery identifies a cached answer.
type answerQuery struct {
	// Kind and Name say what was asked, e.g. the outdated count of "brew".
	Kind string
	Name string
	// Version invalidates the answer when it changes.
	Version string
	// TTL is how long a successful answer stays valid.
	TTL time.Duration
	// FailureTTL is how long a failed check is remembered; 0 means
	// failedAnswerTTL. A failure is never remembered for longer than TTL.
	FailureTTL time.Duration
}

func (q answerQuery) key() string {
	return q.Kind + ":" + q.Name
}

// logName is Name as it is shown in debug records. A name can be an AWS
// profile, and those are sometimes named after the account.
func (q answerQuery) logName() string {
	return redact.AWSAccountIDs(q.Name)
}

// answerCache serves answers from disk and, within one run, from memory:
// several sections of `status` ask about the same tool at the same time.
type answerCache struct {
	// files opens the directory of cached answers. It returns nil when no
	// cache directory is available, which only disables caching.
	files func() *cache.FileCache
	now   func() time.Time
	// refresh reports whether cached answers are to be ignored.
	refresh func() bool

	mu      sync.Mutex
	pending map[string]*pendingAnswer
}

// pendingAnswer is an answer that is being, or has been, obtained in this run.
type pendingAnswer struct {
	once  sync.Once
	value any
	err   error
}

// newAnswerCache returns a cache that stores its answers in dir, which is
// only resolved and created when the first answer is needed.
func newAnswerCache(dir func() (string, error), now func() time.Time, refresh func() bool) *answerCache {
	return &answerCache{
		files: sync.OnceValue(func() *cache.FileCache {
			path, err := dir()
			if err != nil {
				return nil
			}
			files, err := cache.NewFileCacheInDir(path)
			if err != nil {
				return nil
			}
			return files
		}),
		now:     now,
		refresh: refresh,
		pending: make(map[string]*pendingAnswer),
	}
}

// userUpdateCacheDir is <user cache dir>/allbctl/updates.
func userUpdateCacheDir() (string, error) {
	base, err := cache.UserDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "allbctl", "updates"), nil
}

// updateAnswers caches the update checks of this process. Tests point it at
// a directory of their own.
var updateAnswers = newAnswerCache(userUpdateCacheDir, time.Now, func() bool { return refreshUpdates })

// pendingFor returns the in-run slot for key, creating it when needed.
func (c *answerCache) pendingFor(key string) *pendingAnswer {
	c.mu.Lock()
	defer c.mu.Unlock()
	slot, ok := c.pending[key]
	if !ok {
		slot = &pendingAnswer{}
		c.pending[key] = slot
	}
	return slot
}

// forget drops the cached answer to a question, on disk and in memory.
func (c *answerCache) forget(ctx context.Context, kind, name string) {
	key := answerQuery{Kind: kind, Name: name}.key()
	c.mu.Lock()
	// In-run slots are per version of the tool: "<key>:<version>".
	maps.DeleteFunc(c.pending, func(slot string, _ *pendingAnswer) bool {
		return strings.HasPrefix(slot, key+":")
	})
	c.mu.Unlock()

	files := c.files()
	if files == nil {
		return
	}
	if err := files.Delete(key); err != nil {
		telemetry.Logger.DebugContext(ctx, answerCacheWriteFailedMessage, "kind", kind, "name", name, "error", err.Error())
	}
}

// cachedAnswerFor answers query from the cache when it holds a fresh
// answer, and otherwise asks, remembering what it is told — a failure too,
// for failedAnswerTTL. Concurrent callers with the same query share one ask.
func cachedAnswerFor[T any](
	ctx context.Context, store *answerCache, query answerQuery, ask func(ctx context.Context) (T, error),
) (T, error) {
	slot := store.pendingFor(query.key() + ":" + query.Version)
	slot.once.Do(func() {
		slot.value, slot.err = answerThroughDisk(ctx, store, query, ask)
	})
	value, ok := slot.value.(T)
	if !ok && slot.err == nil {
		return value, fmt.Errorf("cached %s of %s has an unexpected type", query.Kind, query.Name)
	}
	return value, slot.err
}

// answerThroughDisk is cachedAnswerFor without the in-run sharing.
func answerThroughDisk[T any](
	ctx context.Context, store *answerCache, query answerQuery, ask func(ctx context.Context) (T, error),
) (T, error) {
	files := store.files()
	stored, reason := readCachedAnswer[T](store, files, query)
	if reason == "" {
		age := store.now().Sub(stored.CheckedAt)
		telemetry.Logger.DebugContext(ctx, answerCacheHitMessage,
			"kind", query.Kind,
			"name", query.logName(),
			"age_seconds", int64(age.Seconds()),
			"failed", stored.Failure != "",
		)
		if stored.Failure != "" {
			return stored.Value, fmt.Errorf("%s (failed %s ago; not asked again yet)", stored.Failure, age.Round(time.Second))
		}
		return stored.Value, nil
	}

	start := time.Now()
	value, err := ask(ctx)
	telemetry.Logger.DebugContext(ctx, answerCacheMissMessage,
		"kind", query.Kind,
		"name", query.logName(),
		"reason", reason,
		"duration_ms", time.Since(start).Milliseconds(),
		"failed", err != nil,
	)
	if ctx.Err() != nil {
		// Interrupted: whatever came back says nothing about the tool.
		return value, err
	}

	answer := cachedAnswer[T]{CheckedAt: store.now(), Value: value}
	if err != nil {
		answer.Failure = err.Error()
	}
	if files != nil {
		if writeErr := files.Set(query.key(), query.Version, answer); writeErr != nil {
			// The cache only saves time; the answer is still good.
			telemetry.Logger.DebugContext(ctx, answerCacheWriteFailedMessage,
				"kind", query.Kind, "name", query.logName(), "error", writeErr.Error())
		}
	}
	return value, err
}

// readCachedAnswer returns the stored answer to query, or the reason there
// is none that may be served.
func readCachedAnswer[T any](store *answerCache, files *cache.FileCache, query answerQuery) (cachedAnswer[T], string) {
	var stored cachedAnswer[T]
	if store.refresh() {
		return stored, missRefreshRequested
	}
	if files == nil {
		return stored, missNotCached
	}
	raw, ok := files.Get(query.key(), query.Version)
	if !ok || json.Unmarshal(raw, &stored) != nil || stored.CheckedAt.IsZero() {
		return cachedAnswer[T]{}, missNotCached
	}

	ttl := query.TTL
	if stored.Failure != "" {
		failureTTL := failedAnswerTTL
		if query.FailureTTL > 0 {
			failureTTL = query.FailureTTL
		}
		ttl = min(ttl, failureTTL)
	}
	// An answer from the future (the clock was set back) is not trusted.
	if age := store.now().Sub(stored.CheckedAt); age < 0 || age >= ttl {
		return cachedAnswer[T]{}, missExpired
	}
	return stored, ""
}

// executableFingerprint identifies the installed copy of a tool: where it
// is, its size and when it last changed. Upgrading or replacing the tool
// changes it. It is "" when the tool cannot be found.
func executableFingerprint(bin string) string {
	path, err := exec.LookPath(bin)
	if err != nil {
		return ""
	}
	if resolved, resolveErr := filepath.EvalSymlinks(path); resolveErr == nil {
		path = resolved
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())
}

// cachedPackageUpdates is checkPackageUpdates served from the cache. The
// count is asked for again once it is outdatedCountTTL old, when the
// package manager itself changed, after `allbctl update` ran the manager,
// and with --refresh.
func cachedPackageUpdates(ctx context.Context, manager string) (int, error) {
	if _, ok := packageUpdateChecks[manager]; !ok {
		return 0, nil
	}
	query := answerQuery{
		Kind:    answerKindOutdatedCount,
		Name:    manager,
		Version: executableFingerprint(getCommandForManager(manager)),
		TTL:     outdatedCountTTL,
	}
	return cachedAnswerFor(ctx, updateAnswers, query, func(ctx context.Context) (int, error) {
		return checkPackageUpdates(ctx, manager)
	})
}

// latestRelease is the newest upstream release of a tool.
type latestRelease struct {
	Version string `json:"version"`
	LTS     bool   `json:"lts"`
}

// cachedLatestRelease asks source for the newest release of the tool named
// key at most once per latestVersionTTL.
func cachedLatestRelease(ctx context.Context, key string, source latestVersionFunc) (latestRelease, error) {
	query := answerQuery{Kind: answerKindLatestVersion, Name: key, Version: latestVersionFormat, TTL: latestVersionTTL}
	return cachedAnswerFor(ctx, updateAnswers, query, func(ctx context.Context) (latestRelease, error) {
		version, isLTS, err := source(ctx)
		return latestRelease{Version: version, LTS: isLTS}, err
	})
}
