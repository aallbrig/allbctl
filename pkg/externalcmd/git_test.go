package externalcmd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/google/go-github/github"
)

// newSourceRepo creates a local repository with one commit and returns its
// path. Cloning from a local path keeps these tests off the network.
func newSourceRepo(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	if err = os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	if _, err = worktree.Add("README.md"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	_, err = worktree.Commit("initial commit", &git.CommitOptions{
		Author: &object.Signature{Name: "Test Author", Email: "author@example.invalid", When: time.Unix(0, 0)},
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return dir
}

func TestCloneGithubRepoClonesIntoNamedDirectory(t *testing.T) {
	source := newSourceRepo(t)
	target := t.TempDir()

	cloned, err := CloneGithubRepo(target, &github.Repository{
		Name:     new("example"),
		CloneURL: new(source),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cloned == nil {
		t.Fatal("expected a repository, got nil")
	}
	if _, err = os.Stat(filepath.Join(target, "example", "README.md")); err != nil {
		t.Errorf("cloned working tree is missing README.md: %v", err)
	}
}

func TestCloneGithubRepoSkipsExistingDirectory(t *testing.T) {
	target := t.TempDir()
	existing := filepath.Join(target, "example")
	if err := os.Mkdir(existing, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// The clone URL is unreachable on purpose: it must never be contacted.
	cloned, err := CloneGithubRepo(target, &github.Repository{
		Name:     new("example"),
		CloneURL: new(filepath.Join(target, "does-not-exist")),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cloned != nil {
		t.Error("an existing directory must not be cloned over")
	}
	entries, err := os.ReadDir(existing)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("existing directory was modified: %v", entries)
	}
}

func TestCloneGithubRepoReportsCloneFailure(t *testing.T) {
	target := t.TempDir()

	_, err := CloneGithubRepo(target, &github.Repository{
		Name:     new("example"),
		CloneURL: new(filepath.Join(target, "does-not-exist")),
	})
	if err == nil {
		t.Fatal("expected an error cloning from a path that is not a repository")
	}
}

type failingProvider struct{ err error }

func (f failingProvider) GetGitClient() (GitClient, error) { return GitClient{}, f.err }

func TestCloneGithubRepoReportsProviderFailure(t *testing.T) {
	want := errors.New("no client")
	original := gitProvider
	gitProvider = failingProvider{err: want}
	t.Cleanup(func() { gitProvider = original })

	target := t.TempDir()
	_, err := CloneGithubRepo(target, &github.Repository{Name: new("example")})
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if _, statErr := os.Stat(filepath.Join(target, "example")); statErr == nil {
		t.Error("nothing should be created when no client is available")
	}
}
