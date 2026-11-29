package cmd

import (
	"testing"
)

func Test_Notices(t *testing.T) {
	if got, want := notInstalledNotice("git"), "git: not installed"; got != want {
		t.Errorf("notInstalledNotice() = %q, want %q", got, want)
	}

	for goos, want := range map[string]string{
		goosDarwin:  "systemctl: not available on macOS",
		goosWindows: "systemctl: not available on Windows",
		goosLinux:   "systemctl: not available on Linux",
		"freebsd":   "systemctl: not available on freebsd",
	} {
		if got := notAvailableNotice("systemctl", goos); got != want {
			t.Errorf("notAvailableNotice(%s) = %q, want %q", goos, got, want)
		}
	}
}

func Test_SystemctlNotice(t *testing.T) {
	tests := []struct {
		goos      string
		installed bool
		want      string
	}{
		{goosLinux, true, ""},
		// A container, or a distribution with another init system.
		{goosLinux, false, "systemctl: not installed"},
		{goosDarwin, false, "systemctl: not available on macOS"},
		{goosWindows, false, "systemctl: not available on Windows"},
		// Something called systemctl on PATH does not make systemd available.
		{goosDarwin, true, "systemctl: not available on macOS"},
	}
	for _, tt := range tests {
		if got := systemctlNotice(tt.goos, tt.installed); got != tt.want {
			t.Errorf("systemctlNotice(%s, installed=%v) = %q, want %q", tt.goos, tt.installed, got, tt.want)
		}
	}
}

func Test_CloudCLIsNotInstalledNotice(t *testing.T) {
	if got, want := cloudCLIsNotInstalledNotice(), "cloud CLIs (aws, gcloud, az, kubectl): not installed"; got != want {
		t.Errorf("cloudCLIsNotInstalledNotice() = %q, want %q", got, want)
	}
}

func Test_SrcReposProblem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if _, problem := srcRepos(t.Context()); problem != "~/src: no such directory" {
		t.Errorf("srcRepos() without ~/src: problem = %q", problem)
	}

	mustMkdirAll(t, home+"/src/not-a-repo")
	if _, problem := srcRepos(t.Context()); problem != "~/src: no git repositories" {
		t.Errorf("srcRepos() with an empty ~/src: problem = %q", problem)
	}

	mustMkdirAll(t, home+"/src/project/.git")
	repos, problem := srcRepos(t.Context())
	if problem != "" || len(repos) != 1 {
		t.Errorf("srcRepos() = %v, %q; want one repository and no problem", repos, problem)
	}
}
