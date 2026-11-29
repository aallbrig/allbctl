package cmd

import (
	"errors"
	"os/user"
	"testing"
)

func Test_HardwareLabel(t *testing.T) {
	tests := []struct {
		name     string
		platform string
		hostname string
		want     string
	}{
		{"platform and hostname", "ubuntu", "devbox", "devbox ubuntu"},
		{"platform only", "darwin", "", "darwin"},
		{"hostname only", "", "devbox", "devbox Unknown"},
		{"neither", "", "", "Unknown"},
		{"hostname already in platform", "devbox-os", "devbox", "devbox-os"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hardwareLabel(tt.platform, tt.hostname); got != tt.want {
				t.Errorf("hardwareLabel(%q, %q) = %q, want %q", tt.platform, tt.hostname, got, tt.want)
			}
		})
	}
}

func Test_FormatStatusHeader(t *testing.T) {
	want := "dev@devbox\nallbctl v1.2.3 (commit abc1234)\n\n"
	if got := formatStatusHeader("dev", "devbox", "v1.2.3", "abc1234"); got != want {
		t.Errorf("formatStatusHeader() = %q, want %q", got, want)
	}
}

func Test_FormatMemoryTotal(t *testing.T) {
	tests := []struct {
		bytes uint64
		want  string
	}{
		{16 << 30, "16.0 GiB"},
		{36 << 30, "36.0 GiB"},
		// What a "16 GB" machine reports after firmware reservations.
		{16_000_000_000, "14.9 GiB"},
		{0, "0.0 GiB"},
	}
	for _, tt := range tests {
		if got := formatMemoryTotal(tt.bytes); got != tt.want {
			t.Errorf("formatMemoryTotal(%d) = %q, want %q", tt.bytes, got, tt.want)
		}
	}
}

func Test_CountRuntimes(t *testing.T) {
	tests := map[string]int{
		"":                                  0,
		"Go (1.25.5)":                       1,
		"Go (1.25.5), Node.js (22.1.0), JS": 3,
	}
	for input, want := range tests {
		if got := countRuntimes(input); got != want {
			t.Errorf("countRuntimes(%q) = %d, want %d", input, got, want)
		}
	}
}

func Test_FirstNonEmpty(t *testing.T) {
	if got := firstNonEmpty("", "second", "third"); got != "second" {
		t.Errorf("firstNonEmpty() = %q, want %q", got, "second")
	}
	if got := firstNonEmpty("", ""); got != "" {
		t.Errorf("firstNonEmpty() of empty values = %q, want empty", got)
	}
}

func Test_GatherSystemSummary(t *testing.T) {
	t.Setenv("USER", "")
	t.Setenv("USERNAME", "fallback-user")
	t.Setenv("SHELL", "")
	t.Setenv("COMSPEC", "")

	summary := gatherSystemSummary(t.Context())

	if summary.User != "fallback-user" {
		t.Errorf("User = %q, want USERNAME to be used when USER is empty", summary.User)
	}
	if summary.Shell != statusUnknown {
		t.Errorf("Shell = %q, want %q when neither SHELL nor COMSPEC is set", summary.Shell, statusUnknown)
	}
	if summary.Hostname == "" || summary.OS == "" || summary.Memory == "" || summary.Hardware == "" || summary.Terminal == "" {
		t.Errorf("summary has empty fields: %+v", summary)
	}
}

// With neither USER nor USERNAME in the environment (cron, `env -i`, some
// containers) the account database still knows who is running allbctl.
func TestCurrentUserNameFallsBackToTheAccountDatabase(t *testing.T) {
	account := func() (*user.User, error) { return &user.User{Username: "dev"}, nil }
	unknown := func() (*user.User, error) { return nil, errors.New("no such user") }

	tests := []struct {
		name   string
		env    map[string]string
		lookup func() (*user.User, error)
		want   string
	}{
		{"USER wins", map[string]string{"USER": "env-user", "USERNAME": "other"}, account, "env-user"},
		{"USERNAME is next", map[string]string{"USERNAME": "win-user"}, account, "win-user"},
		{"empty environment", nil, account, "dev"},
		{"nothing knows", nil, unknown, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := currentUserName(fakeEnv(tt.env), tt.lookup); got != tt.want {
				t.Errorf("currentUserName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatStatusHeaderWithoutAUser(t *testing.T) {
	assertText(t, formatStatusHeader("dev", "dev-laptop", "1.2.3", "abc1234"),
		"dev@dev-laptop\nallbctl 1.2.3 (commit abc1234)\n\n")
	assertText(t, formatStatusHeader("", "dev-laptop", "1.2.3", "abc1234"),
		"dev-laptop\nallbctl 1.2.3 (commit abc1234)\n\n")
}
