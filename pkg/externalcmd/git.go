// Package externalcmd wraps version-control operations behind small
// facades so callers do not depend on a particular git implementation.
package externalcmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/google/go-github/github"
)

var gitProvider gitClientProvider = &GitClientProvider{}

// Auth is the authentication method used for every clone. Nil means
// anonymous access.
var Auth transport.AuthMethod

// GitClient is a facade for git operations
type GitClient struct{}

// PlainClone clones the repository at url into dir, with a working tree.
func (gitClient *GitClient) PlainClone(dir string, url string) (*git.Repository, error) {
	return git.PlainClone(dir, false, &git.CloneOptions{
		URL:  url,
		Auth: Auth,
	})
}

type gitClientProvider interface {
	GetGitClient() (GitClient, error)
}

// GitClientProvider provides git client facade
type GitClientProvider struct{}

// GetGitClient is the implementation that actually returns the git client
func (provider *GitClientProvider) GetGitClient() (GitClient, error) {
	return GitClient{}, nil
}

// CloneGithubRepo clones repository into a directory named after it under
// targetDir. When that directory already exists nothing is cloned and a nil
// repository is returned.
func CloneGithubRepo(targetDir string, repository *github.Repository) (*git.Repository, error) {
	client, err := gitProvider.GetGitClient()
	if err != nil {
		return nil, err
	}

	repositoryDir := filepath.Join(targetDir, repository.GetName())
	if _, statErr := os.Stat(repositoryDir); !errors.Is(statErr, fs.ErrNotExist) {
		return nil, nil
	}

	return client.PlainClone(repositoryDir, repository.GetCloneURL())
}
