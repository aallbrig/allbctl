package cmd

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func Test_ParseBrowserVersion_LabelsAndNoise(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"version label", "Opera version 105.0.4970.21", "105.0.4970.21"},
		{"version label without a number after it", "Vivaldi version stable 6.5.3206.48", "6.5.3206.48"},
		{"warning and error lines are skipped", "WARNING: 1.0 sandbox\nerror: 2.0 gpu\nMicrosoft Edge 120.0.2210.91", "120.0.2210.91"},
		{"only noise", "Gtk-Message: 11:15:45.479: Failed to load module", ""},
		{"blank lines", "\n\n  \nMozilla Firefox 121.0\n", "121.0"},
		{"version glued to punctuation", "Chromium (120.0.6099.109)", "120.0.6099.109"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseBrowserVersion(tt.output); got != tt.want {
				t.Errorf("parseBrowserVersion(%q) = %q, want %q", tt.output, got, tt.want)
			}
		})
	}
}

func Test_IsVersionString(t *testing.T) {
	tests := map[string]bool{
		"120.0.6099.109": true,
		"1.2":            true,
		"":               false,
		"120":            false,
		"v1.2":           false,
		"SetupMetrics":   false,
	}
	for input, want := range tests {
		if got := isVersionString(input); got != want {
			t.Errorf("isVersionString(%q) = %v, want %v", input, got, want)
		}
	}
}

func Test_FormatBrowsers(t *testing.T) {
	if got := formatBrowsers(nil); got != "" {
		t.Errorf("formatBrowsers(nil) = %q, want empty", got)
	}

	browsers := []BrowserInfo{
		{Name: "Chrome", Version: "120.0.6099.109"},
		{Name: "Safari", Version: browserVersionInstalled},
		{Name: "Opera"},
	}
	if got, want := formatBrowsers(browsers), "  Chrome (120.0.6099.109), Safari, Opera\n"; got != want {
		t.Errorf("formatBrowsers() = %q, want %q", got, want)
	}
}

func Test_DetectInstalledBrowsers(t *testing.T) {
	dir := t.TempDir()
	touch := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatalf("creating %s: %v", path, err)
		}
		return path
	}
	first := touch("first-browser")
	fallback := touch("fallback-browser")
	unversioned := touch("unversioned-browser")
	missing := filepath.Join(dir, "missing-browser")

	locations := []browserLocation{
		{Name: "First", Paths: []string{first, fallback}},
		{Name: "Absent", Paths: []string{missing}},
		{Name: "Fallback", Paths: []string{missing, fallback}},
		{Name: "Unversioned", Paths: []string{unversioned}},
	}
	versions := map[string]string{first: "1.0", fallback: "2.0"}

	got := detectInstalledBrowsers(t.Context(), locations, func(_ context.Context, path string) string { return versions[path] })
	want := []BrowserInfo{
		{Name: "First", Version: "1.0"},
		{Name: "Fallback", Version: "2.0"},
		{Name: "Unversioned", Version: browserVersionInstalled},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("detectInstalledBrowsers() = %+v, want %+v", got, want)
	}
}

func Test_HighestVersion(t *testing.T) {
	tests := []struct {
		name  string
		names []string
		want  string
	}{
		{"single", []string{"120.0.6099.109"}, "120.0.6099.109"},
		{"older version sorts first by name", []string{"119.0.6045.200", "120.0.6099.71"}, "120.0.6099.71"},
		{"components compare as numbers", []string{"120.0.6099.71", "120.0.6099.109"}, "120.0.6099.109"},
		{"more digits in the major version", []string{"99.0.4844.84", "100.0.4896.60"}, "100.0.4896.60"},
		{"order does not matter", []string{"120.0.6099.109", "119.0.6045.200"}, "120.0.6099.109"},
		{"names that are not versions are ignored", []string{"SetupMetrics", "Installer", "121.0.2277.83"}, "121.0.2277.83"},
		{"nothing version-like", []string{"SetupMetrics"}, ""},
		{"empty", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := highestVersion(tt.names); got != tt.want {
				t.Errorf("highestVersion(%v) = %q, want %q", tt.names, got, tt.want)
			}
		})
	}
}

func Test_GetWindowsBrowserVersion(t *testing.T) {
	// Lay out <tmp>/Google/Chrome/Application the way Chrome does on Windows.
	appDir := filepath.Join(t.TempDir(), "Google", "Chrome", "Application")
	// An update leaves the previous version's directory behind for a while.
	for _, sub := range []string{"SetupMetrics", "119.0.6045.200", "120.0.6099.109", "120.0.6099.71"} {
		if err := os.MkdirAll(filepath.Join(appDir, sub), 0o750); err != nil {
			t.Fatalf("creating %s: %v", sub, err)
		}
	}
	// A file that looks like a version must not be mistaken for the version directory.
	if err := os.WriteFile(filepath.Join(appDir, "1.0.0.manifest"), nil, 0o600); err != nil {
		t.Fatalf("creating manifest: %v", err)
	}

	if got, want := getWindowsBrowserVersion(filepath.Join(appDir, "chrome.exe")), "120.0.6099.109"; got != want {
		t.Errorf("getWindowsBrowserVersion(chrome) = %q, want %q", got, want)
	}

	// Browsers other than Chrome and Edge have no version directory.
	otherDir := filepath.Join(t.TempDir(), "Mozilla Firefox")
	if err := os.MkdirAll(filepath.Join(otherDir, "121.0"), 0o750); err != nil {
		t.Fatalf("creating directory: %v", err)
	}
	if got := getWindowsBrowserVersion(filepath.Join(otherDir, "firefox.exe")); got != "" {
		t.Errorf("getWindowsBrowserVersion(firefox) = %q, want empty", got)
	}

	// A missing install directory yields no version.
	if got := getWindowsBrowserVersion(filepath.Join(t.TempDir(), "Microsoft", "Edge", "Application", "msedge.exe")); got != "" {
		t.Errorf("getWindowsBrowserVersion(missing dir) = %q, want empty", got)
	}
}

func Test_BrowserTables(t *testing.T) {
	for _, family := range linuxBrowsers {
		for _, source := range family {
			if source.Name == "" || (source.Command == "") == (source.FlatpakID == "") {
				t.Errorf("linux browser source %+v must have a name and exactly one of Command or FlatpakID", source)
			}
		}
	}

	wantOrder := []string{"Chrome", "Firefox", "Safari", "Brave", "Edge", "Opera", "Vivaldi"}
	macOrder := make([]string, 0, len(macBrowsers))
	for _, location := range macBrowsers {
		macOrder = append(macOrder, location.Name)
	}
	if !reflect.DeepEqual(macOrder, wantOrder) {
		t.Errorf("macOS browser order = %v, want %v", macOrder, wantOrder)
	}

	for _, location := range windowsBrowsers() {
		if len(location.Paths) != 2 {
			t.Errorf("windows browser %s has %d candidate paths, want 2", location.Name, len(location.Paths))
		}
	}
}
