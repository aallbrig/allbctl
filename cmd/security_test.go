package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fingerprints below are made up; they only have the right shape.
const sampleSSHAddList = `256 SHA256:EXAMPLEexampleEXAMPLEexampleEXAMPLEexample00 dev@example.test (ED25519)
4096 SHA256:FAKEfakeFAKEfakeFAKEfakeFAKEfakeFAKEfake000 work laptop key (RSA)
`

const sampleGPGListKeys = `/home/demo/.gnupg/pubring.kbx
-----------------------------
pub   rsa4096/0A1B2C3D 2024-01-01 [SC]
      0000000000000000000000000000000000000000
uid         [ultimate] Example Dev <dev@example.test>
uid         [ultimate] Example Dev (work) <work@example.test>
sub   rsa4096/4E5F6A7B 2024-01-01 [E]

pub   ed25519/89ABCDEF 2025-06-01 [SC] [expires: 2027-06-01]
      1111111111111111111111111111111111111111
uid         [  full  ] Release Bot <bot@example.test>
`

const sampleKeyctlShow = `Keyring
 123456789 --alswrv   1000 65534  keyring: _uid.1000
 234567890 --alswrv   1000  1000   \_ user: example-token
 345678901 --alswrv   1000  1000   \_ logon: example-session
`

func TestParseSSHAddList(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   []string
	}{
		{
			name:   "two identities",
			output: sampleSSHAddList,
			want: []string{
				"256 SHA256:EXAMPLEexampl... dev@example.test (ED25519)",
				"4096 SHA256:FAKEfakeFAKEf... work laptop key (RSA)",
			},
		},
		{
			name:   "empty agent",
			output: "The agent has no identities.\n",
			want:   []string{},
		},
		{
			name:   "no output",
			output: "",
			want:   []string{},
		},
		{
			name:   "short fingerprints are kept whole",
			output: "256 SHA256:short comment (ED25519)\n",
			want:   []string{"256 SHA256:short comment (ED25519)"},
		},
		{
			name:   "malformed lines are skipped",
			output: "garbage\n256 SHA256:short comment\n",
			want:   []string{"256 SHA256:short comment"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSSHAddList(tt.output)
			if got == nil {
				t.Fatal("parseSSHAddList() returned nil, want an initialized slice")
			}
			assertStrings(t, got, tt.want)
		})
	}
}

// TestParseSSHAddListNeverShowsFullFingerprint guards the truncation that
// keeps full key fingerprints out of pasted output.
func TestParseSSHAddListNeverShowsFullFingerprint(t *testing.T) {
	for _, key := range parseSSHAddList(sampleSSHAddList) {
		if strings.Contains(key, "EXAMPLEexampleEXAMPLE") || strings.Contains(key, "FAKEfakeFAKEfake") {
			t.Errorf("fingerprint was not shortened: %q", key)
		}
	}
}

func TestParseGPGKeyList(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   []string
	}{
		{
			name:   "two keys, first uid of each",
			output: sampleGPGListKeys,
			want: []string{
				"rsa4096/0A1B2C3D - Example Dev <dev@example.test>",
				"ed25519/89ABCDEF - Release Bot <bot@example.test>",
			},
		},
		{
			name:   "no keys",
			output: "",
			want:   []string{},
		},
		{
			name:   "uid without a preceding pub line is ignored",
			output: "uid         [ultimate] Orphan <orphan@example.test>\n",
			want:   []string{},
		},
		{
			name:   "CRLF output from Windows gpg",
			output: "pub   rsa2048/CAFEF00D 2023-03-03 [SC]\r\nuid         [ unknown] Win Dev <win@example.test>\r\n",
			want:   []string{"rsa2048/CAFEF00D - Win Dev <win@example.test>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseGPGKeyList(tt.output)
			if got == nil {
				t.Fatal("parseGPGKeyList() returned nil, want an initialized slice")
			}
			assertStrings(t, got, tt.want)
		})
	}
}

func TestParseKeyctlShow(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"keyring with entries", sampleKeyctlShow, "3 keys in user keyring"},
		{"header only", "Keyring\n", ""},
		{"no output", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseKeyctlShow(tt.output); got != tt.want {
				t.Errorf("parseKeyctlShow() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatSecurityInfo(t *testing.T) {
	populated := &SecurityInfo{
		SSHKeys:     []string{"256 SHA256:short dev@example.test (ED25519)"},
		GPGKeys:     []string{"rsa4096/0A1B2C3D - Example Dev <dev@example.test>"},
		KeyringInfo: "3 keys in user keyring",
	}
	empty := &SecurityInfo{SSHKeys: []string{}, GPGKeys: []string{}}

	tests := []struct {
		name        string
		info        *SecurityInfo
		showKeyring bool
		want        []string
	}{
		{
			name:        "linux with keys",
			info:        populated,
			showKeyring: true,
			want: []string{
				"Security/Authentication Status:",
				"",
				"  SSH Keys (loaded in agent):",
				"    - 256 SHA256:short dev@example.test (ED25519)",
				"",
				"  GPG Keys:",
				"    - rsa4096/0A1B2C3D - Example Dev <dev@example.test>",
				"",
				"  Kernel Keyring:",
				"    3 keys in user keyring",
			},
		},
		{
			name:        "linux with nothing",
			info:        empty,
			showKeyring: true,
			want: []string{
				"Security/Authentication Status:",
				"",
				"  SSH Keys (loaded in agent):",
				"    No keys loaded",
				"",
				"  GPG Keys:",
				"    No GPG keys found",
				"",
				"  Kernel Keyring:",
				"    No keys in user keyring",
			},
		},
		{
			name:        "macOS and Windows have no keyring section",
			info:        populated,
			showKeyring: false,
			want: []string{
				"Security/Authentication Status:",
				"",
				"  SSH Keys (loaded in agent):",
				"    - 256 SHA256:short dev@example.test (ED25519)",
				"",
				"  GPG Keys:",
				"    - rsa4096/0A1B2C3D - Example Dev <dev@example.test>",
				"",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertText(t, formatSecurityInfo(tt.info, tt.showKeyring), strings.Join(tt.want, "\n")+"\n")
		})
	}
}

// TestMissingSecurityToolIsNotRun verifies a tool that is not installed
// contributes nothing instead of failing.
func TestMissingSecurityToolIsNotRun(t *testing.T) {
	tools := &fakeSecurityTools{outputs: map[string]string{sshAddBinary: sampleSSHAddList}}
	host := fakeSecurityHost(goosLinux, tools)
	host.installed = func(string) bool { return false }

	info := host.gather(t.Context())
	if len(tools.ran) != 0 || len(info.SSHKeys) != 0 {
		t.Errorf("gather() ran %v and found %v, want neither", tools.ran, info.SSHKeys)
	}
}

// fakeEnv builds a getenv function over a fixed set of variables.
func fakeEnv(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestGnupgHomeCandidates(t *testing.T) {
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want []string
	}{
		{
			name: "linux default",
			goos: "linux",
			env:  map[string]string{"HOME": "/home/demo"},
			want: []string{"/home/demo/.gnupg"},
		},
		{
			name: "macOS default",
			goos: "darwin",
			env:  map[string]string{"HOME": "/Users/demo"},
			want: []string{"/Users/demo/.gnupg"},
		},
		{
			name: "GNUPGHOME overrides everything",
			goos: "linux",
			env:  map[string]string{"HOME": "/home/demo", "GNUPGHOME": "/srv/keys"},
			want: []string{"/srv/keys"},
		},
		{
			name: "windows checks APPDATA and the profile",
			goos: "windows",
			env:  map[string]string{"APPDATA": `C:\Users\demo\AppData\Roaming`, "USERPROFILE": `C:\Users\demo`},
			want: []string{`C:\Users\demo\AppData\Roaming\gnupg`, `C:\Users\demo\.gnupg`},
		},
		{
			name: "windows Git Bash prefers HOME over USERPROFILE",
			goos: "windows",
			env:  map[string]string{"HOME": `C:\Users\demo`, "USERPROFILE": `C:\Users\someone`},
			want: []string{`C:\Users\demo\.gnupg`},
		},
		{
			name: "windows GNUPGHOME overrides APPDATA",
			goos: "windows",
			env:  map[string]string{"GNUPGHOME": `D:\keys`, "APPDATA": `C:\Users\demo\AppData\Roaming`},
			want: []string{`D:\keys`},
		},
		{
			name: "APPDATA is ignored off Windows",
			goos: "linux",
			env:  map[string]string{"HOME": "/home/demo", "APPDATA": "/tmp/appdata"},
			want: []string{"/home/demo/.gnupg"},
		},
		{
			name: "no home at all means nowhere to look",
			goos: "linux",
			env:  map[string]string{},
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertStrings(t, gnupgHome.candidates(tt.goos, fakeEnv(tt.env)), tt.want)
		})
	}
}

func TestAnyDirExists(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pubring.kbx")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	missing := filepath.Join(dir, "missing")

	tests := []struct {
		name  string
		paths []string
		want  bool
	}{
		{"no candidates", nil, false},
		{"missing directory", []string{missing}, false},
		{"a file is not a home directory", []string{file}, false},
		{"existing directory", []string{dir}, true},
		{"later candidate exists", []string{missing, dir}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := anyDirExists(tt.paths); got != tt.want {
				t.Errorf("anyDirExists(%v) = %v, want %v", tt.paths, got, tt.want)
			}
		})
	}
}

// TestGatherSecurityInfoDoesNotCreateGnupgHome verifies the read-only probe
// leaves a host without a GnuPG home exactly as it found it.
func TestGatherSecurityInfoDoesNotCreateGnupgHome(t *testing.T) {
	home := t.TempDir()
	gnupgHome := filepath.Join(home, "gnupg-home")
	t.Setenv("GNUPGHOME", gnupgHome)

	t.Setenv("SSH_AUTH_SOCK", "")

	info := gatherSecurityInfo(t.Context())

	if len(info.GPGKeys) != 0 {
		t.Errorf("GPGKeys = %v, want none when there is no GnuPG home", info.GPGKeys)
	}
	if _, err := os.Stat(gnupgHome); !os.IsNotExist(err) {
		t.Errorf("gatherSecurityInfo() created %s (stat error: %v)", gnupgHome, err)
	}
}

func TestToolHomeCandidates(t *testing.T) {
	tests := []struct {
		name string
		home toolHome
		goos string
		env  map[string]string
		want []string
	}{
		{
			name: "gcloud on linux",
			home: gcloudHome,
			goos: "linux",
			env:  map[string]string{"HOME": "/home/demo"},
			want: []string{"/home/demo/.config/gcloud"},
		},
		{
			name: "gcloud on windows",
			home: gcloudHome,
			goos: "windows",
			env:  map[string]string{"APPDATA": `C:\Users\demo\AppData\Roaming`, "USERPROFILE": `C:\Users\demo`},
			want: []string{`C:\Users\demo\AppData\Roaming\gcloud`, `C:\Users\demo\.config\gcloud`},
		},
		{
			name: "gcloud override",
			home: gcloudHome,
			goos: "darwin",
			env:  map[string]string{"HOME": "/Users/demo", "CLOUDSDK_CONFIG": "/opt/gcloud-config"},
			want: []string{"/opt/gcloud-config"},
		},
		{
			name: "azure on windows ignores APPDATA",
			home: azureHome,
			goos: "windows",
			env:  map[string]string{"APPDATA": `C:\Users\demo\AppData\Roaming`, "USERPROFILE": `C:\Users\demo`},
			want: []string{`C:\Users\demo\.azure`},
		},
		{
			name: "azure override",
			home: azureHome,
			goos: "linux",
			env:  map[string]string{"HOME": "/home/demo", "AZURE_CONFIG_DIR": "/srv/azure"},
			want: []string{"/srv/azure"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertStrings(t, tt.home.candidates(tt.goos, fakeEnv(tt.env)), tt.want)
		})
	}
}

func TestToolHomeExists(t *testing.T) {
	dir := t.TempDir()

	t.Setenv("GNUPGHOME", dir)
	if !gnupgHome.exists() {
		t.Error("exists() = false for an existing GnuPG home")
	}

	t.Setenv("GNUPGHOME", filepath.Join(dir, "missing"))
	if gnupgHome.exists() {
		t.Error("exists() = true for a missing GnuPG home")
	}
}
