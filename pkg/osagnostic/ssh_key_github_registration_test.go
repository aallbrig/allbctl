package osagnostic

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	// testPublicBlob stands in for the base64 body of a public key file.
	testPublicBlob = "AAAAplaceholder"
	ghListKeys     = "gh ssh-key list"
)

// registrationOn returns a registration for a key under a temp directory,
// wired to a fake host. The key file is not created.
func registrationOn(t *testing.T, fake *fakeHost) SSHKeyGitHubRegistration {
	t.Helper()
	return SSHKeyGitHubRegistration{
		KeyPath: filepath.Join(t.TempDir(), ".ssh", "id_rsa.pub"),
		host:    fake.host(),
	}
}

func writeKey(t *testing.T, registration SSHKeyGitHubRegistration, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(registration.KeyPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(registration.KeyPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
}

func TestNewSSHKeyGitHubRegistration_DefaultsToHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	registration := NewSSHKeyGitHubRegistration()

	if want := filepath.Join(home, ".ssh", "id_rsa.pub"); registration.KeyPath != want {
		t.Errorf("KeyPath = %q, want %q", registration.KeyPath, want)
	}
	if registration.Name() != "SSH Key GitHub Registration" {
		t.Errorf("Name() = %q", registration.Name())
	}
}

func TestSSHKey_Validate(t *testing.T) {
	testCases := []struct {
		name      string
		key       string // empty means no key file
		installed []string
		results   map[string]fakeResult
		wantErr   error // nil means success; errAny means "some error"
		wantOut   string
		wantRuns  []string
	}{
		{
			name:      "no key file",
			installed: []string{"gh"},
			wantErr:   os.ErrNotExist,
			wantOut:   "SSH KEY NOT FOUND",
		},
		{
			name:    "GitHub CLI missing",
			key:     "ssh-rsa " + testPublicBlob + " comment\n",
			wantErr: errGitHubCLINotFound,
			wantOut: "GITHUB CLI NOT FOUND (required for SSH key registration)",
		},
		{
			name:      "malformed key file",
			key:       "garbage\n",
			installed: []string{"gh"},
			wantErr:   errSSHKeyInvalid,
			wantOut:   "INVALID SSH KEY FORMAT",
		},
		{
			name:      "gh exits non-zero",
			key:       "ssh-rsa " + testPublicBlob + "\n",
			installed: []string{"gh"},
			results:   map[string]fakeResult{ghListKeys: {err: errExit}},
			wantErr:   errGitHubNotAuthenticated,
			wantOut:   "NOT AUTHENTICATED WITH GITHUB CLI",
			wantRuns:  []string{ghListKeys},
		},
		{
			name:      "gh cannot be run",
			key:       "ssh-rsa " + testPublicBlob + "\n",
			installed: []string{"gh"},
			results:   map[string]fakeResult{ghListKeys: {err: errAny}},
			wantErr:   errAny,
			wantOut:   "CANNOT LIST GITHUB SSH KEYS",
			wantRuns:  []string{ghListKeys},
		},
		{
			name:      "key not in the registered list",
			key:       "ssh-rsa " + testPublicBlob + "\n",
			installed: []string{"gh"},
			results:   map[string]fakeResult{ghListKeys: {output: "other-title ssh-rsa AAAAOTHER 2020-01-01\n"}},
			wantErr:   errSSHKeyNotRegistered,
			wantOut:   "SSH KEY NOT REGISTERED WITH GITHUB",
			wantRuns:  []string{ghListKeys},
		},
		{
			name:      "key registered",
			key:       "ssh-rsa " + testPublicBlob + " comment\n",
			installed: []string{"gh"},
			results:   map[string]fakeResult{ghListKeys: {output: "title ssh-rsa " + testPublicBlob + " 2020-01-01\n"}},
			wantOut:   "SSH KEY REGISTERED WITH GITHUB",
			wantRuns:  []string{ghListKeys},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeHost{installed: tc.installed, results: tc.results}
			registration := registrationOn(t, fake)
			if tc.key != "" {
				writeKey(t, registration, tc.key)
			}

			out, err := registration.Validate(context.Background())

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Validate() error = %v, want %v", err, tc.wantErr)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("output = %q, want it to contain %q", out, tc.wantOut)
			}
			if !slices.Equal(fake.commands, tc.wantRuns) {
				t.Errorf("commands = %q, want %q", fake.commands, tc.wantRuns)
			}
		})
	}
}

// errAny is an arbitrary failure that is not an exit status.
var errAny = errors.New("arbitrary failure")

func TestSSHKey_Validate_UnreadableKey(t *testing.T) {
	fake := &fakeHost{installed: []string{"gh"}}
	registration := registrationOn(t, fake)
	// A directory where the key file should be exists but cannot be read
	// as a file.
	if err := os.MkdirAll(registration.KeyPath, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	out, err := registration.Validate(context.Background())
	if err == nil {
		t.Fatal("Validate() should fail when the key cannot be read")
	}
	if !strings.Contains(out.String(), "CANNOT READ SSH KEY") {
		t.Errorf("output = %q, want CANNOT READ SSH KEY", out)
	}
}

func TestSSHKey_Install_GeneratesAndRegistersAMissingKey(t *testing.T) {
	fake := &fakeHost{installed: []string{"gh"}, hostname: "testhost"}
	registration := registrationOn(t, fake)
	privateKeyPath := strings.TrimSuffix(registration.KeyPath, ".pub")
	keygen := "ssh-keygen -t rsa -b 4096 -f " + privateKeyPath + " -N "
	register := "gh ssh-key add " + registration.KeyPath + " --title allbctl-testhost"

	// The fake ssh-keygen "creates" the key as a side effect of being run.
	base := fake.host()
	registration.host.combinedOutput = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == "ssh-keygen" {
			writeKey(t, registration, "ssh-rsa "+testPublicBlob+" generated\n")
		}
		return base.combinedOutput(ctx, name, args...)
	}

	out, err := registration.Install(context.Background())
	if err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out)
	}

	if want := []string{keygen, ghListKeys, register}; !slices.Equal(fake.commands, want) {
		t.Errorf("commands = %q, want %q", fake.commands, want)
	}
	for _, deadline := range fake.deadlines {
		if deadline <= 0 {
			t.Error("a command ran without a deadline")
		}
	}
	for _, fragment := range []string{
		"Generating SSH key...", "SSH key generated", "SSH KEY NOT REGISTERED WITH GITHUB",
		"Registering SSH key with GitHub...", "SSH key registered with GitHub",
	} {
		if !strings.Contains(out.String(), fragment) {
			t.Errorf("output = %q, want it to contain %q", out, fragment)
		}
	}
}

func TestSSHKey_Install_DoesNothingWhenAlreadyRegistered(t *testing.T) {
	fake := &fakeHost{
		installed: []string{"gh"},
		results:   map[string]fakeResult{ghListKeys: {output: "title ssh-rsa " + testPublicBlob + "\n"}},
	}
	registration := registrationOn(t, fake)
	writeKey(t, registration, "ssh-rsa "+testPublicBlob+"\n")

	if _, err := registration.Install(context.Background()); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if want := []string{ghListKeys}; !slices.Equal(fake.commands, want) {
		t.Errorf("commands = %q, want only the registration check %q", fake.commands, want)
	}
}

func TestSSHKey_Install_FallsBackWhenHostnameIsUnknown(t *testing.T) {
	fake := &fakeHost{installed: []string{"gh"}} // no hostname
	registration := registrationOn(t, fake)
	writeKey(t, registration, "ssh-rsa "+testPublicBlob+"\n")

	if _, err := registration.Install(context.Background()); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	last := fake.commands[len(fake.commands)-1]
	if !strings.HasSuffix(last, "--title allbctl-allbctl-generated") {
		t.Errorf("registration command = %q, want the fallback title", last)
	}
}

func TestSSHKey_Install_ReportsFailures(t *testing.T) {
	testCases := []struct {
		name      string
		key       string
		installed []string
		results   map[string]fakeResult
		wantErr   error
		wantOut   string
		wantLast  string
	}{
		{
			name:      "key generation fails",
			installed: []string{"gh"},
			results:   map[string]fakeResult{"ssh-keygen": {err: errAny}},
			wantErr:   errAny,
			wantOut:   "Failed to generate SSH key",
			wantLast:  "ssh-keygen",
		},
		{
			// Regression: this used to be reported as success.
			name:      "not authenticated",
			key:       "ssh-rsa " + testPublicBlob + "\n",
			installed: []string{"gh"},
			results:   map[string]fakeResult{ghListKeys: {err: errExit}},
			wantErr:   errGitHubNotAuthenticated,
			wantOut:   "gh auth login",
			wantLast:  ghListKeys,
		},
		{
			// Regression: this used to be reported as success.
			name:    "GitHub CLI missing",
			key:     "ssh-rsa " + testPublicBlob + "\n",
			wantErr: errGitHubCLINotFound,
			wantOut: "Please install GitHub CLI first",
		},
		{
			name:      "registration fails",
			key:       "ssh-rsa " + testPublicBlob + "\n",
			installed: []string{"gh"},
			results:   map[string]fakeResult{"gh": {output: "HTTP 422\n", err: errAny}, ghListKeys: {}},
			wantErr:   errAny,
			wantOut:   "Failed to register SSH key",
			wantLast:  "gh ssh-key add",
		},
		{
			name:      "malformed key is not registered",
			key:       "garbage\n",
			installed: []string{"gh"},
			wantErr:   errSSHKeyInvalid,
			wantOut:   "INVALID SSH KEY FORMAT",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeHost{installed: tc.installed, results: tc.results, hostname: "testhost"}
			registration := registrationOn(t, fake)
			if tc.key != "" {
				writeKey(t, registration, tc.key)
			}

			out, err := registration.Install(context.Background())

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Install() error = %v, want %v", err, tc.wantErr)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("output = %q, want it to contain %q", out, tc.wantOut)
			}
			switch {
			case tc.wantLast == "" && len(fake.commands) != 0:
				t.Errorf("commands = %q, want none", fake.commands)
			case tc.wantLast != "" && (len(fake.commands) == 0 || !strings.HasPrefix(fake.commands[len(fake.commands)-1], tc.wantLast)):
				t.Errorf("commands = %q, want the last one to start with %q", fake.commands, tc.wantLast)
			}
		})
	}
}

func TestSSHKey_Uninstall(t *testing.T) {
	fake := &fakeHost{installed: []string{"gh"}}

	out, err := registrationOn(t, fake).Uninstall(context.Background())
	if err != nil {
		t.Errorf("Uninstall() error = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "Cannot auto-uninstall SSH key registration") {
		t.Errorf("output = %q, want a manual-removal notice", out)
	}
	if len(fake.commands) != 0 {
		t.Errorf("ran %v; Uninstall must not run anything", fake.commands)
	}
}
