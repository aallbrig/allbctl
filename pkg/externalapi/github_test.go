package externalapi

import (
	"context"
	"strings"
	"testing"
)

func TestGetAuthTokenReadsTheEnvironment(t *testing.T) {
	t.Setenv(GithubAuthEnvVar, "placeholder-value")

	var provider IGithubTokenProvider = &GithubAuthTokenProvider{}
	got, err := provider.GetAuthToken()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "placeholder-value" {
		t.Errorf("GetAuthToken() = %q, want the value of %s", got, GithubAuthEnvVar)
	}
}

func TestGetAuthTokenFailsWhenUnset(t *testing.T) {
	t.Setenv(GithubAuthEnvVar, "")

	got, err := (&GithubAuthTokenProvider{}).GetAuthToken()
	if err == nil {
		t.Fatal("expected an error when the variable is empty")
	}
	if !strings.Contains(err.Error(), GithubAuthEnvVar) {
		t.Errorf("err = %q, want it to name %s", err, GithubAuthEnvVar)
	}
	if got != "" {
		t.Errorf("GetAuthToken() = %q, want empty on error", got)
	}
}

func TestTokenSourceReturnsItsAccessToken(t *testing.T) {
	token, err := (&tokenSource{AccessToken: "placeholder-value"}).Token()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token.AccessToken != "placeholder-value" {
		t.Errorf("AccessToken = %q, want the configured value", token.AccessToken)
	}
}

func TestGetGithubClientWiresBothServices(t *testing.T) {
	var provider IGithubClientProvider = &GithubClientProvider{}

	// Building a client is purely local; no request is made.
	client, err := provider.GetGithubClient(context.Background(), "placeholder-value")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client.Users == nil {
		t.Error("Users service is nil")
	}
	if client.Search == nil {
		t.Error("Search service is nil")
	}
}
