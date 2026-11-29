package cmd

import (
	"slices"
	"testing"
)

func TestNormalizeManagerNames(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{"nothing requested", nil, nil},
		{"trims and lower-cases", []string{" APT", "Npm "}, []string{"apt", "npm"}},
		{"drops duplicates, keeps order", []string{"npm", "apt", "NPM"}, []string{"npm", "apt"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeManagerNames(tt.input); !slices.Equal(got, tt.want) {
				t.Errorf("normalizeManagerNames(%v) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestSelectUpdatableManagers(t *testing.T) {
	registry := []packageManagerUpdate{
		{Name: "apt", NeedsSudo: true, Commands: [][]string{{"apt-get", "upgrade", "-y"}}},
		{Name: "brew", Commands: [][]string{{"brew", "upgrade"}}},
		{Name: "npm", Commands: [][]string{{"npm", "update", "-g"}}},
	}

	tests := []struct {
		name        string
		detected    []string
		requested   []string
		wantNames   []string
		wantSkipped []string
	}{
		{
			name:      "everything detected is selected in registry order",
			detected:  []string{"npm", "pip", "apt"},
			wantNames: []string{"apt", "npm"},
		},
		{
			name:      "--managers narrows the selection",
			detected:  []string{"apt", "npm"},
			requested: []string{"npm"},
			wantNames: []string{"npm"},
		},
		{
			name:        "a requested manager that is not installed is skipped",
			detected:    []string{"npm"},
			requested:   []string{"brew", "npm"},
			wantNames:   []string{"npm"},
			wantSkipped: []string{"Skipping brew: not detected on this system"},
		},
		{
			name:        "a detected manager that cannot be updated is skipped",
			detected:    []string{"pip", "npm"},
			requested:   []string{"pip"},
			wantSkipped: []string{"Skipping pip: not a supported updatable manager"},
		},
		{
			name:      "skip notices follow the order of --managers",
			detected:  nil,
			requested: []string{"zzz", "apt"},
			wantSkipped: []string{
				"Skipping zzz: not detected on this system",
				"Skipping apt: not detected on this system",
			},
		},
		{
			name: "nothing detected",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selected, skipped := selectUpdatableManagers(registry, tt.detected, tt.requested)
			if got := updateManagerNames(selected); !slices.Equal(got, tt.wantNames) {
				t.Errorf("selected = %v, want %v", got, tt.wantNames)
			}
			if !slices.Equal(skipped, tt.wantSkipped) {
				t.Errorf("skipped = %v, want %v", skipped, tt.wantSkipped)
			}
		})
	}
}

func TestFormatUpdateCommand(t *testing.T) {
	if got := formatUpdateCommand([]string{"apt-get", "upgrade", "-y"}, true); got != "sudo apt-get upgrade -y" {
		t.Errorf("formatUpdateCommand(sudo) = %q", got)
	}
	if got := formatUpdateCommand([]string{"brew", "upgrade"}, false); got != "brew upgrade" {
		t.Errorf("formatUpdateCommand() = %q", got)
	}
}

func TestFormatUpdatePlanLine(t *testing.T) {
	mgr := packageManagerUpdate{Name: "brew", Description: "Update Homebrew and upgrade all formulae and casks"}

	if got, want := formatUpdatePlanLine(mgr, 0), "  brew:        Update Homebrew and upgrade all formulae and casks"; got != want {
		t.Errorf("formatUpdatePlanLine(0) = %q, want %q", got, want)
	}
	want := "  brew:        Update Homebrew and upgrade all formulae and casks (3 updates available)"
	if got := formatUpdatePlanLine(mgr, 3); got != want {
		t.Errorf("formatUpdatePlanLine(3) = %q, want %q", got, want)
	}
}

func TestUpdateRegistryUsesKnownManagers(t *testing.T) {
	for _, mgr := range getUpdatableManagers() {
		if _, ok := findPackageManager(mgr.Name); !ok {
			t.Errorf("updatable manager %q is not in the package manager registry, so it can never be detected", mgr.Name)
		}
	}
}

func TestRunUpdateCommand_RequiresACommandThatExists(t *testing.T) {
	err := runUpdateCommand(t.Context(), []string{"allbctl-definitely-not-a-real-command"}, false)
	if err == nil {
		t.Error("runUpdateCommand() with a missing command returned no error")
	}
}
