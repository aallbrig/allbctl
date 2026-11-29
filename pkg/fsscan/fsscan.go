// Package fsscan finds files by extension under a directory tree without
// ever doing unbounded work.
//
// Source trees routinely contain millions of files under dependency and
// build directories. A scan here is bounded three ways: heavy directories
// are pruned, depth is capped, and the walk stops when its context ends.
package fsscan

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// DefaultMaxDepth is how many directory levels below the root are searched.
const DefaultMaxDepth = 6

// Options tune a scan. The zero value is ready to use.
type Options struct {
	// MaxDepth is the number of directory levels below root to descend.
	// Zero means DefaultMaxDepth.
	MaxDepth int
	// SkipDirs replaces the default set of pruned directory names.
	SkipDirs map[string]struct{}
}

// defaultSkipDirs are dependency, build, VCS and tool-cache directories
// that are large and never hold files a user would consider "theirs".
// Several of the tools behind them keep their own state in SQLite or
// LevelDB files, which is exactly what a database-file scan must not
// report.
var defaultSkipDirs = map[string]struct{}{
	// Version control.
	".git": {}, ".hg": {}, ".svn": {},
	// Dependencies and build output.
	"node_modules": {}, "vendor": {}, "bower_components": {},
	"target": {}, "build": {}, "dist": {}, "out": {}, "bin": {}, "obj": {},
	".venv": {}, "venv": {}, "__pycache__": {}, ".tox": {}, "site-packages": {},
	".gradle": {}, ".m2": {}, ".cargo": {}, ".cache": {}, ".terraform": {},
	"Library": {}, "Pods": {}, "DerivedData": {}, ".next": {}, ".nuxt": {},
	// Type checker, linter, test runner and task runner caches.
	".mypy_cache": {}, ".pytest_cache": {}, ".ruff_cache": {}, ".nox": {},
	".eggs": {}, ".ipynb_checkpoints": {}, ".direnv": {}, ".dart_tool": {},
	".pub-cache": {}, ".turbo": {}, ".parcel-cache": {}, ".angular": {},
	".svelte-kit": {}, ".nx": {}, ".yarn": {}, ".pnpm-store": {}, ".npm": {},
	".bundle": {}, ".stack-work": {}, ".vagrant": {},
	// IDE state.
	".idea": {}, ".vscode": {}, ".vs": {}, ".fleet": {},
	// Browser and Electron profile caches.
	"Caches": {}, "Cache": {}, "Code Cache": {}, "GPUCache": {},
	"CachedData": {}, "IndexedDB": {}, "Service Worker": {},
}

// FindByExtension returns the paths under root whose file name ends with one
// of the given extensions (case-insensitive, leading dot included, e.g.
// ".sqlite"), grouped by the extension that matched.
//
// It never returns an error: unreadable directories are skipped, and when
// ctx ends the results gathered so far are returned. The second return value
// reports whether the scan covered the whole (pruned, depth-capped) tree.
func FindByExtension(ctx context.Context, root string, extensions []string, opts Options) (map[string][]string, bool) {
	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}
	skip := opts.SkipDirs
	if skip == nil {
		skip = defaultSkipDirs
	}

	exts := make([]string, len(extensions))
	for i, ext := range extensions {
		exts[i] = strings.ToLower(ext)
	}

	found := make(map[string][]string)
	complete := true
	rootDepth := depth(root)

	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			complete = false
			return filepath.SkipAll
		}
		if err != nil {
			// Unreadable entry: skip it (and its subtree if a directory).
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return visitDir(path, entry.Name(), root, rootDepth, maxDepth, skip)
		}
		if ext, ok := matchExtension(entry.Name(), exts); ok {
			found[ext] = append(found[ext], path)
		}
		return nil
	})
	if walkErr != nil {
		complete = false
	}

	return found, complete
}

func visitDir(path, name, root string, rootDepth, maxDepth int, skip map[string]struct{}) error {
	if path == root {
		return nil
	}
	if _, pruned := skip[name]; pruned {
		return filepath.SkipDir
	}
	if depth(path)-rootDepth > maxDepth {
		return filepath.SkipDir
	}
	return nil
}

func matchExtension(name string, exts []string) (string, bool) {
	lower := strings.ToLower(name)
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) {
			return ext, true
		}
	}
	return "", false
}

func depth(path string) int {
	return strings.Count(filepath.Clean(path), string(filepath.Separator))
}

// gitRepoSkipDirs are pruned while looking for repositories. The list is
// short on purpose: the search never descends into a repository, so build
// output inside projects is not visited anyway.
var gitRepoSkipDirs = map[string]struct{}{
	"node_modules": {}, ".cache": {}, ".venv": {}, "venv": {}, "__pycache__": {},
}

// FindGitRepos returns the root directories of git repositories under root,
// in lexical order.
//
// A directory counts as a repository when it contains a ".git" entry (a
// directory, or a file as used by worktrees and submodules). The search does
// not descend into a repository once found: submodules and linked worktrees
// are part of their parent project, and skipping repository contents is what
// keeps the walk fast on large source trees.
//
// Like FindByExtension it is bounded by depth and by ctx, never fails, and
// reports whether the search was complete.
func FindGitRepos(ctx context.Context, root string, opts Options) ([]string, bool) {
	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}
	skip := opts.SkipDirs
	if skip == nil {
		skip = gitRepoSkipDirs
	}

	var repos []string
	complete := true
	rootDepth := depth(root)

	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			complete = false
			return filepath.SkipAll
		}
		if err != nil {
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() {
			return nil
		}
		if isGitRepo(path) {
			repos = append(repos, path)
			return filepath.SkipDir
		}
		return visitDir(path, entry.Name(), root, rootDepth, maxDepth, skip)
	})
	if walkErr != nil {
		complete = false
	}

	return repos, complete
}

func isGitRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}
