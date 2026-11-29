package fsscan_test

import (
	"context"
	"os"
	"path/filepath"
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

	found, complete := fsscan.FindByExtension(context.Background(), root, []string{".db", ".sqlite"}, fsscan.Options{})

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

	found, _ := fsscan.FindByExtension(context.Background(), root, []string{".db"}, fsscan.Options{})

	if got := found[".db"]; len(got) != 1 || got[0] != keep {
		t.Errorf(".db = %v, want only %s", got, keep)
	}
}

func TestFindByExtensionHonorsMaxDepth(t *testing.T) {
	root := t.TempDir()
	shallow := touch(t, root, "a/one.db")
	touch(t, root, "a/b/c/deep.db")

	found, _ := fsscan.FindByExtension(context.Background(), root, []string{".db"}, fsscan.Options{MaxDepth: 1})

	if got := found[".db"]; len(got) != 1 || got[0] != shallow {
		t.Errorf(".db = %v, want only %s", got, shallow)
	}
}

func TestFindByExtensionCustomSkipDirs(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "private/a.db")
	inNodeModules := touch(t, root, "node_modules/b.db")

	found, _ := fsscan.FindByExtension(context.Background(), root, []string{".db"},
		fsscan.Options{SkipDirs: map[string]struct{}{"private": {}}})

	if got := found[".db"]; len(got) != 1 || got[0] != inNodeModules {
		t.Errorf(".db = %v, want only %s", got, inNodeModules)
	}
}

func TestFindByExtensionStopsWhenContextEnds(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "a/one.db")

	ctx, cancel := context.WithCancel(context.Background())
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
	found, _ := fsscan.FindByExtension(context.Background(), filepath.Join(t.TempDir(), "nope"), []string{".db"}, fsscan.Options{})
	if len(found) != 0 {
		t.Errorf("found %v under a missing root, want nothing", found)
	}
}

func TestFindByExtensionIsDeterministic(t *testing.T) {
	root := t.TempDir()
	want := []string{touch(t, root, "a.db"), touch(t, root, "b.db"), touch(t, root, "c/d.db")}

	found, _ := fsscan.FindByExtension(context.Background(), root, []string{".db"}, fsscan.Options{})

	got := found[".db"]
	if !sort.StringsAreSorted(got) || len(got) != len(want) {
		t.Errorf(".db = %v, want lexical order %v", got, want)
	}
}
