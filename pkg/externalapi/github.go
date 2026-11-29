// Package externalapi wraps the third-party web APIs allbctl talks to
// behind small interfaces, so callers can be tested without the network.
package externalapi

import (
	"context"
	"fmt"
	"os"

	"github.com/google/go-github/github"
	"golang.org/x/oauth2"
)

// GithubAuthEnvVar is the name of the environment variable the GitHub CLI
// and allbctl read an access token from. See
// https://cli.github.com/manual/gh_help_environment (GH_TOKEN is the other
// default).
const GithubAuthEnvVar = "GITHUB_TOKEN"

type tokenSource struct {
	AccessToken string
}

func (t *tokenSource) Token() (*oauth2.Token, error) {
	token := &oauth2.Token{
		AccessToken: t.AccessToken,
	}
	return token, nil
}

// IGithubTokenProvider supplies a GitHub access token.
type IGithubTokenProvider interface {
	GetAuthToken() (string, error)
}

// GithubAuthTokenProvider reads the GitHub access token from the
// environment.
type GithubAuthTokenProvider struct{}

// GetAuthToken returns the token held in GithubAuthEnvVar, or an error when
// the variable is unset or empty.
func (provider *GithubAuthTokenProvider) GetAuthToken() (string, error) {
	authToken := os.Getenv(GithubAuthEnvVar)
	if authToken == "" {
		return "", fmt.Errorf("%s envvar not set", GithubAuthEnvVar)
	}

	return authToken, nil
}

type githubUsersService interface {
	Get(ctx context.Context, userName string) (user *github.User, response *github.Response, err error)
}

type githubSearchService interface {
	Repositories(ctx context.Context, query string, opt *github.SearchOptions) (*github.RepositoriesSearchResult,
		*github.Response, error)
}

// GithubClient is this program's facade of github API client
type GithubClient struct {
	Users  githubUsersService
	Search githubSearchService
}

// IGithubClientProvider builds a GithubClient authenticated with an access
// token.
type IGithubClientProvider interface {
	GetGithubClient(ctx context.Context, accessToken string) (client GithubClient, err error)
}

// GithubClientProvider allows consumer to get a GithubClient
type GithubClientProvider struct{}

// GetGithubClient returns a GithubClient whose requests carry accessToken.
// ctx supplies the HTTP client used for those requests (see
// oauth2.NewClient); building the client performs no network I/O.
func (provider *GithubClientProvider) GetGithubClient(ctx context.Context, accessToken string) (GithubClient, error) {
	oauthClient := oauth2.NewClient(ctx, &tokenSource{
		AccessToken: accessToken,
	})
	ghClient := github.NewClient(oauthClient)

	return GithubClient{
		Users:  ghClient.Users,
		Search: ghClient.Search,
	}, nil
}
