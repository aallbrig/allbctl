package languages

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aallbrig/allbctl/pkg/proc"
)

// newRepo creates a throwaway repository with one commit containing the
// given files and returns its path and HEAD commit hash. The repository is
// built in-process; only the code under test shells out to git.
func newRepo(t *testing.T, files map[string]string) (path, head string) {
	t.Helper()
	if !proc.Exists("git") {
		t.Skip("git is not installed")
	}

	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	for name, content := range files {
		full := filepath.Join(dir, name)
		if err = os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatalf("mkdir for %s: %v", name, err)
		}
		if err = os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if _, err = worktree.Add(name); err != nil {
			t.Fatalf("add %s: %v", name, err)
		}
	}
	hash, err := worktree.Commit("initial commit", &git.CommitOptions{
		Author: &object.Signature{Name: "Test Author", Email: "author@example.invalid", When: time.Unix(0, 0)},
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return dir, hash.String()
}

func TestGetHeadCommit(t *testing.T) {
	repo, head := newRepo(t, map[string]string{"main.go": "package main\n"})

	got, err := GetHeadCommit(t.Context(), repo)
	if err != nil {
		t.Fatalf("GetHeadCommit() error = %v", err)
	}
	if got != head {
		t.Errorf("GetHeadCommit() = %q, want %q", got, head)
	}
}

func TestDetectLanguages(t *testing.T) {
	repo, _ := newRepo(t, map[string]string{
		"main.go":                  "package main\n\nfunc main() {}\n", // 29 bytes
		"script.py":                "print(1)\n",                       // 9 bytes
		"vendor/dep/dep.go":        "package dep // vendored code is not counted\n",
		"notes.unknown-extension":  "ignored\n",
		"web/node_modules/x/x.js":  "ignored();\n",
		"scripts/build/release.sh": "#!/bin/sh\n", // 10 bytes
	})

	got, err := DetectLanguages(t.Context(), repo)
	if err != nil {
		t.Fatalf("DetectLanguages() error = %v", err)
	}

	want := []LanguageBreakdown{
		{Name: "Go", Size: 29, Percent: 60},
		{Name: "Shell", Size: 10, Percent: 20},
		{Name: "Python", Size: 9, Percent: 18},
	}
	if len(got) != len(want) {
		t.Fatalf("DetectLanguages() = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("breakdown[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestGitFailuresAreReported(t *testing.T) {
	if !proc.Exists("git") {
		t.Skip("git is not installed")
	}
	notARepo := t.TempDir()
	// Stop git from discovering an enclosing repository above the temp dir.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(notARepo))

	if _, err := GetHeadCommit(t.Context(), notARepo); err == nil {
		t.Error("GetHeadCommit() should fail outside a repository")
	}
	if _, err := DetectLanguages(t.Context(), notARepo); err == nil {
		t.Error("DetectLanguages() should fail outside a repository")
	}
}

func TestContextCancellationStopsGit(t *testing.T) {
	repo, _ := newRepo(t, map[string]string{"main.go": "package main\n"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := GetHeadCommit(ctx, repo); err == nil {
		t.Error("GetHeadCommit() should fail with a cancelled context")
	}
	if _, err := DetectLanguages(ctx, repo); err == nil {
		t.Error("DetectLanguages() should fail with a cancelled context")
	}
}
