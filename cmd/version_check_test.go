package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		name     string
		v1       string
		v2       string
		expected int
	}{
		{"equal versions", "1.2.3", "1.2.3", 0},
		{"v1 greater major", "2.0.0", "1.9.9", 1},
		{"v1 less major", "1.0.0", "2.0.0", -1},
		{"v1 greater minor", "1.5.0", "1.4.9", 1},
		{"v1 less minor", "1.2.0", "1.3.0", -1},
		{"v1 greater patch", "1.2.5", "1.2.3", 1},
		{"v1 less patch", "1.2.1", "1.2.3", -1},
		{"different lengths v1 longer", "1.2.3.4", "1.2.3", 1},
		{"different lengths v2 longer", "1.2.3", "1.2.3.1", -1},
		{"missing components are zero", "1.2", "1.2.0", 0},
		{"numeric, not lexical, comparison", "1.10.0", "1.9.0", 1},
		{"non-numeric components compare as zero", "1.2.x", "1.2.0", 0},
		{"surrounding whitespace is ignored", " 1.2.3 ", "1.2.3", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := compareVersions(tt.v1, tt.v2)
			if result != tt.expected {
				t.Errorf("compareVersions(%s, %s) = %d, want %d", tt.v1, tt.v2, result, tt.expected)
			}
		})
	}
}

func TestNewerVersion(t *testing.T) {
	if got := newerVersion("1.2.3", "1.3.0", true); got == nil || got.Current != "1.2.3" || got.Available != "1.3.0" || !got.IsLTS {
		t.Errorf("newerVersion(1.2.3, 1.3.0, true) = %+v, want an LTS update to 1.3.0", got)
	}
	for _, latest := range []string{"1.2.3", "1.0.0", ""} {
		if got := newerVersion("1.2.3", latest, false); got != nil {
			t.Errorf("newerVersion(1.2.3, %q) = %+v, want nil", latest, got)
		}
	}
}

func TestFormatUpdateArrow(t *testing.T) {
	tests := []struct {
		name    string
		current string
		update  *UpdateInfo
		want    string
	}{
		{"no update", "1.2.3", nil, "1.2.3"},
		{"update", "1.2.3", &UpdateInfo{Current: "1.2.3", Available: "1.3.0"}, "1.2.3 → 1.3.0"},
		{"LTS update", "18.0.0", &UpdateInfo{Current: "18.0.0", Available: "22.11.0", IsLTS: true}, "18.0.0 → 22.11.0 (LTS)"},
		{"same version is not an update", "1.2.3", &UpdateInfo{Current: "1.2.3", Available: "1.2.3"}, "1.2.3"},
		{"empty available version", "1.2.3", &UpdateInfo{Current: "1.2.3"}, "1.2.3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatUpdateArrow(tt.current, tt.update); got != tt.want {
				t.Errorf("formatUpdateArrow() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPickNodeLTS(t *testing.T) {
	const index = `[
		{"version": "v23.1.0", "lts": false},
		{"version": "v22.11.0", "lts": "Jod"},
		{"version": "v20.18.0", "lts": "Iron"}
	]`
	var releases []nodeRelease
	if err := json.Unmarshal([]byte(index), &releases); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}

	if got := pickNodeLTS(releases); got != "22.11.0" {
		t.Errorf("pickNodeLTS() = %q, want the newest LTS release 22.11.0", got)
	}
	if got := pickNodeLTS(releases[:1]); got != "" {
		t.Errorf("pickNodeLTS() with no LTS release = %q, want empty", got)
	}
}

func TestPickLatestCycle(t *testing.T) {
	const cycles = `[
		{"cycle": "3.14", "latest": "", "lts": false},
		{"cycle": "3.13", "latest": "3.13.1", "lts": false},
		{"cycle": "3.12", "latest": "3.12.8", "lts": true}
	]`
	var decoded []endOfLifeCycle
	if err := json.Unmarshal([]byte(cycles), &decoded); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}

	if latest, isLTS := pickLatestCycle(decoded); latest != "3.13.1" || isLTS {
		t.Errorf("pickLatestCycle() = %q, %v; want 3.13.1, false", latest, isLTS)
	}
	if latest, isLTS := pickLatestCycle(decoded[2:]); latest != "3.12.8" || !isLTS {
		t.Errorf("pickLatestCycle() = %q, %v; want 3.12.8, true", latest, isLTS)
	}
	if latest, _ := pickLatestCycle(nil); latest != "" {
		t.Errorf("pickLatestCycle(nil) = %q, want empty", latest)
	}
}

func TestPickLatestCycle_LTSGivenAsADate(t *testing.T) {
	// endoflife.date reports LTS as a date for some products; that must
	// decode rather than fail the whole lookup.
	var decoded []endOfLifeCycle
	if err := json.Unmarshal([]byte(`[{"cycle": "22", "latest": "22.11.0", "lts": "2024-10-29"}]`), &decoded); err != nil {
		t.Fatalf("decoding fixture: %v", err)
	}
	if latest, _ := pickLatestCycle(decoded); latest != "22.11.0" {
		t.Errorf("pickLatestCycle() = %q, want 22.11.0", latest)
	}
}

func TestPickStableGo(t *testing.T) {
	releases := []goRelease{
		{Version: "go1.26rc1", Stable: false},
		{Version: "go1.25.5", Stable: true},
		{Version: "go1.24.11", Stable: true},
	}
	if got := pickStableGo(releases); got != "1.25.5" {
		t.Errorf("pickStableGo() = %q, want 1.25.5", got)
	}
	if got := pickStableGo(releases[:1]); got != "" {
		t.Errorf("pickStableGo() with no stable release = %q, want empty", got)
	}
}

func TestCheckJavaUpdate(t *testing.T) {
	tests := []struct {
		name    string
		current string
		want    string // "" means up to date
	}{
		{"newest LTS", "21.0.9", ""},
		{"newer than every LTS", "23.0.1", ""},
		{"old LTS", "17.0.1", "21"},
		{"very old", "11.0.1", "21"},
		{"ancient", "8.0.1", "21"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			update := checkJavaUpdate(tt.current)
			switch {
			case tt.want == "" && update != nil:
				t.Errorf("checkJavaUpdate(%s) = %+v, want nil", tt.current, update)
			case tt.want != "" && (update == nil || update.Available != tt.want || !update.IsLTS):
				t.Errorf("checkJavaUpdate(%s) = %+v, want LTS update to %s", tt.current, update, tt.want)
			}
		})
	}
}

func TestFetchJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "allbctl" {
			http.Error(w, "missing user agent", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/ok":
			if _, err := w.Write([]byte(`{"tag_name": "v1.2.3"}`)); err != nil {
				t.Errorf("writing response: %v", err)
			}
		case "/garbage":
			if _, err := w.Write([]byte(`<html>not json</html>`)); err != nil {
				t.Errorf("writing response: %v", err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var release struct {
		TagName string `json:"tag_name"`
	}

	if err := fetchJSON(t.Context(), server.URL+"/ok", &release); err != nil {
		t.Fatalf("fetchJSON(/ok) error: %v", err)
	}
	if release.TagName != "v1.2.3" {
		t.Errorf("fetchJSON(/ok) decoded tag %q, want v1.2.3", release.TagName)
	}

	if err := fetchJSON(t.Context(), server.URL+"/missing", &release); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("fetchJSON(/missing) error = %v, want one naming the 404 status", err)
	}

	if err := fetchJSON(t.Context(), server.URL+"/garbage", &release); err == nil {
		t.Error("fetchJSON(/garbage) accepted a body that is not JSON")
	}

	server.Close()
	if err := fetchJSON(t.Context(), server.URL+"/ok", &release); err == nil {
		t.Error("fetchJSON() against a closed server returned no error")
	}
}

func TestLookupVersionUpdate_WithoutNetwork(t *testing.T) {
	tests := []struct {
		name    string
		tool    string
		current string
		want    string // "" means no update
	}{
		{"java is resolved from the built-in LTS list", "java", "17.0.1", "21"},
		{"copilot updates itself", "copilot", "0.0.1", ""},
		{"a tool that is not an owner/repo has no release feed", "unknown-tool", "1.0.0", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			update, err := lookupVersionUpdate(t.Context(), tt.tool, tt.current)
			if err != nil {
				t.Fatalf("lookupVersionUpdate() error: %v", err)
			}
			switch {
			case tt.want == "" && update != nil:
				t.Errorf("lookupVersionUpdate() = %+v, want nil", update)
			case tt.want != "" && (update == nil || update.Available != tt.want):
				t.Errorf("lookupVersionUpdate() = %+v, want update to %s", update, tt.want)
			}
		})
	}
}

func TestFormatVersionWithUpdate_UnknownTool(t *testing.T) {
	if got := formatVersionWithUpdate(t.Context(), "unknown-tool", "1.0.0"); got != "1.0.0" {
		t.Errorf("formatVersionWithUpdate(unknown-tool) = %q, want the current version unchanged", got)
	}
}

// TestCheckVersionUpdate_Live queries the real release feeds. The answers
// change over time and the network may be down, so it only checks that a
// lookup never yields a downgrade.
func TestCheckVersionUpdate_Live(t *testing.T) {
	if testing.Short() {
		t.Skip("queries release feeds over the network")
	}

	tests := []struct {
		tool    string
		current string
	}{
		{"Node.js", "18.0.0"},
		{"Python", "3.9.0"},
		{"Go", "1.20.0"},
		{"Ruby", "3.0.0"},
		{"npm", "9.0.0"},
		{"pip", "20.0"},
		{"ollama", "0.1.0"},
	}

	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			update := checkVersionUpdate(t.Context(), tt.tool, tt.current)
			if update == nil {
				t.Logf("%s %s: no update info (offline or rate-limited)", tt.tool, tt.current)
				return
			}
			if compareVersions(update.Available, tt.current) <= 0 {
				t.Errorf("%s: offered %s as an update to %s", tt.tool, update.Available, tt.current)
			}
			t.Logf("%s update available: %s → %s (LTS: %v)", tt.tool, update.Current, update.Available, update.IsLTS)
		})
	}
}

func TestExtractDatabaseVersion(t *testing.T) {
	tests := []struct {
		name     string
		dbName   string
		output   string
		expected string
	}{
		{
			name:     "sqlite3 version",
			dbName:   "sqlite3",
			output:   "3.45.1 2024-01-30 16:01:20 e876e51a0ed5c5b3126f52e532044363a014bc594cfefa87ffb5b82257cc467a",
			expected: "3.45.1",
		},
		{
			name:     "mysql version",
			dbName:   "mysql",
			output:   "mysql  Ver 8.0.39 for Linux on x86_64 (MySQL Community Server - GPL)",
			expected: "8.0.39",
		},
		{
			name:     "postgres version",
			dbName:   "postgres",
			output:   "psql (PostgreSQL) 16.6",
			expected: "16.6",
		},
		{
			name:     "redis version",
			dbName:   "redis",
			output:   "redis-cli 7.0.15",
			expected: "7.0.15",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractDatabaseVersion(tt.dbName, tt.output)
			if result != tt.expected {
				t.Errorf("extractDatabaseVersion(%s, %q) = %q, want %q", tt.dbName, tt.output, result, tt.expected)
			}
		})
	}
}
