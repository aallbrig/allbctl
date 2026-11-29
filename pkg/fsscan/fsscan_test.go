package fsscan_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"

	"github.com/aallbrig/allbctl/pkg/fsscan"
)

func touch(t *testing.T, root string, rel string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFindByExtensionGroupsMatchesCaseInsensitively(t *testing.T) {
	root := t.TempDir()
	a := touch(t, root, "app/data.sqlite")
	b := touch(t, root, "app/CACHE.DB")
	touch(t, root, "app/readme.md")

	found, complete := fsscan.FindByExtension(t.Context(), root, []string{".db", ".sqlite"}, fsscan.Options{})

	if !complete {
		t.Error("scan of a small tree should be complete")
	}
	if got := found[".sqlite"]; len(got) != 1 || got[0] != a {
		t.Errorf(".sqlite = %v, want [%s]", got, a)
	}
	if got := found[".db"]; len(got) != 1 || got[0] != b {
		t.Errorf(".db = %v, want [%s]", got, b)
	}
	if len(found) != 2 {
		t.Errorf("found %d extension groups, want 2: %v", len(found), found)
	}
}

func TestFindByExtensionPrunesDependencyAndVCSDirs(t *testing.T) {
	root := t.TempDir()
	keep := touch(t, root, "proj/keep.db")
	touch(t, root, "proj/node_modules/dep/skip.db")
	touch(t, root, "proj/.git/objects/skip.db")
	touch(t, root, "proj/vendor/skip.db")

	found, _ := fsscan.FindByExtension(t.Context(), root, []string{".db"}, fsscan.Options{})

	if got := found[".db"]; len(got) != 1 || got[0] != keep {
		t.Errorf(".db = %v, want only %s", got, keep)
	}
}

// TestFindByExtensionPrunesToolCaches is the regression test for
// `status db sqlite3 --detail` listing the .db files that type checkers,
// test runners, IDEs and embedded browsers keep in their caches.
func TestFindByExtensionPrunesToolCaches(t *testing.T) {
	root := t.TempDir()
	keep := []string{
		touch(t, root, "proj/data/app.db"),
		touch(t, root, "proj/fixtures/seed.sqlite"),
	}
	for _, cached := range []string{
		"proj/.mypy_cache/3.12/cache.db",
		"proj/tools/.mypy_cache/3.12/cache.db",
		"proj/.pytest_cache/v/state.db",
		"proj/.ruff_cache/0.4.0/index.db",
		"proj/.nox/tests/lib/thing.db",
		"proj/node_modules/dep/skip.db",
		"proj/.venv/lib/skip.db",
		"proj/.tox/py312/skip.db",
		"proj/.gradle/8.5/fileHashes/fileHashes.db",
		"proj/target/debug/incremental.db",
		"proj/.git/modules/skip.db",
		"proj/.idea/dataSources/schema.db",
		"proj/.vscode/extensions/state.db",
		"proj/.vs/proj/v17/Browse.VC.db",
		"proj/.dart_tool/sqflite/dev.db",
		"proj/.direnv/python/skip.db",
		"proj/.ipynb_checkpoints/history.sqlite",
		"proj/.turbo/cache/skip.db",
		"proj/profile/GPUCache/index.db",
		"proj/profile/Code Cache/js/index.db",
		"proj/profile/Service Worker/Database/000003.db",
		"proj/profile/IndexedDB/origin/data.sqlite",
		"proj/app/Caches/thumbs.db",
	} {
		touch(t, root, cached)
	}

	found, _ := fsscan.FindByExtension(t.Context(), root, []string{".db", ".sqlite"}, fsscan.Options{})

	got := slices.Concat(found[".db"], found[".sqlite"])
	sort.Strings(got)
	sort.Strings(keep)
	if len(got) != len(keep) || got[0] != keep[0] || got[1] != keep[1] {
		t.Errorf("found %v, want only %v", got, keep)
	}
}

func TestFindByExtensionHonorsMaxDepth(t *testing.T) {
	root := t.TempDir()
	shallow := touch(t, root, "a/one.db")
	touch(t, root, "a/b/c/deep.db")

	found, _ := fsscan.FindByExtension(t.Context(), root, []string{".db"}, fsscan.Options{MaxDepth: 1})

	if got := found[".db"]; len(got) != 1 || got[0] != shallow {
		t.Errorf(".db = %v, want only %s", got, shallow)
	}
}

func TestFindByExtensionCustomSkipDirs(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "private/a.db")
	inNodeModules := touch(t, root, "node_modules/b.db")

	found, _ := fsscan.FindByExtension(t.Context(), root, []string{".db"},
		fsscan.Options{SkipDirs: map[string]struct{}{"private": {}}})

	if got := found[".db"]; len(got) != 1 || got[0] != inNodeModules {
		t.Errorf(".db = %v, want only %s", got, inNodeModules)
	}
}

func TestFindByExtensionStopsWhenContextEnds(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "a/one.db")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	found, complete := fsscan.FindByExtension(ctx, root, []string{".db"}, fsscan.Options{})

	if complete {
		t.Error("a cancelled scan must report that it is incomplete")
	}
	if len(found) != 0 {
		t.Errorf("cancelled scan found %v, want nothing", found)
	}
}

func TestFindByExtensionMissingRoot(t *testing.T) {
	found, _ := fsscan.FindByExtension(t.Context(), filepath.Join(t.TempDir(), "nope"), []string{".db"}, fsscan.Options{})
	if len(found) != 0 {
		t.Errorf("found %v under a missing root, want nothing", found)
	}
}

func TestFindByExtensionIsDeterministic(t *testing.T) {
	root := t.TempDir()
	want := []string{touch(t, root, "a.db"), touch(t, root, "b.db"), touch(t, root, "c/d.db")}

	found, _ := fsscan.FindByExtension(t.Context(), root, []string{".db"}, fsscan.Options{})

	got := found[".db"]
	if !sort.StringsAreSorted(got) || len(got) != len(want) {
		t.Errorf(".db = %v, want lexical order %v", got, want)
	}
}

func mkdir(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o750); err != nil {
		t.Fatal(err)
	}
}

func TestFindGitReposFindsTopLevelAndGroupedRepos(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "alpha/.git")
	mkdir(t, root, "group/beta/.git")
	mkdir(t, root, "not-a-repo/docs")

	repos, complete := fsscan.FindGitRepos(t.Context(), root, fsscan.Options{})

	want := []string{filepath.Join(root, "alpha"), filepath.Join(root, "group", "beta")}
	if !complete {
		t.Error("search of a small tree should be complete")
	}
	if len(repos) != len(want) || repos[0] != want[0] || repos[1] != want[1] {
		t.Errorf("repos = %v, want %v", repos, want)
	}
}

func TestFindGitReposDoesNotDescendIntoARepository(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "app/.git")
	mkdir(t, root, "app/third_party/sub/.git")    // submodule-style nested repo
	mkdir(t, root, "app/.worktrees/feature/.git") // nested checkout
	mkdir(t, root, "app/node_modules/dep/.git")

	repos, _ := fsscan.FindGitRepos(t.Context(), root, fsscan.Options{})

	if len(repos) != 1 || repos[0] != filepath.Join(root, "app") {
		t.Errorf("repos = %v, want only the outer repository", repos)
	}
}

func TestFindGitReposTreatsGitFileAsRepository(t *testing.T) {
	// Linked worktrees and submodules have a .git *file* pointing elsewhere.
	root := t.TempDir()
	touch(t, root, "linked/.git")

	repos, _ := fsscan.FindGitRepos(t.Context(), root, fsscan.Options{})

	if len(repos) != 1 || repos[0] != filepath.Join(root, "linked") {
		t.Errorf("repos = %v, want the linked checkout", repos)
	}
}

func TestFindGitReposHonorsMaxDepthAndContext(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "a/b/c/deep/.git")

	if repos, _ := fsscan.FindGitRepos(t.Context(), root, fsscan.Options{MaxDepth: 2}); len(repos) != 0 {
		t.Errorf("repos = %v, want none within depth 2", repos)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	repos, complete := fsscan.FindGitRepos(ctx, root, fsscan.Options{})
	if complete || len(repos) != 0 {
		t.Errorf("cancelled search returned %v (complete=%v)", repos, complete)
	}
}
