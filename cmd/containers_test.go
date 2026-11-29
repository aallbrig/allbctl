package cmd

import (
	"strings"
	"testing"
)

func TestOutputLines(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   []string
	}{
		{"empty", "", nil},
		{"only whitespace", " \n\n", nil},
		{"one line", "abc123\n", []string{"abc123"}},
		{"several lines", "abc123\ndef456\n", []string{"abc123", "def456"}},
		{"no trailing newline", "nginx:latest\nredis:7", []string{"nginx:latest", "redis:7"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertStrings(t, outputLines(tt.output), tt.want)
		})
	}
}

func TestParseDetectVirt(t *testing.T) {
	tests := []struct {
		name            string
		output          string
		wantVirtualized bool
		wantType        string
	}{
		{"bare metal", "none\n", false, ""},
		{"no output", "", false, ""},
		{"kvm guest", "kvm\n", true, "kvm"},
		{"wsl", "wsl\n", true, "wsl"},
		{"container without newline", "docker", true, "docker"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			virtualized, virtType := parseDetectVirt(tt.output)
			if virtualized != tt.wantVirtualized || virtType != tt.wantType {
				t.Errorf("parseDetectVirt(%q) = (%v, %q); want (%v, %q)",
					tt.output, virtualized, virtType, tt.wantVirtualized, tt.wantType)
			}
		})
	}
}

func TestFormatContainersReport(t *testing.T) {
	manyImages := make([]string, maxListedImages+1)
	for i := range manyImages {
		manyImages[i] = "example.test/app:latest"
	}

	tests := []struct {
		name   string
		report containersReport
		want   []string
	}{
		{
			name:   "no runtimes on bare metal",
			report: containersReport{Virt: &ContainerInfo{}},
			want: []string{
				"Containers/Virtualization:",
				"",
				"  Virtualization: None detected (bare metal)",
				"  No container runtimes detected",
			},
		},
		{
			name: "docker with a short image list",
			report: containersReport{
				Docker: &ContainerInfo{Runtime: "docker", Running: 1, Images: 2, ImagesList: []string{"nginx:latest", "redis:7"}},
				Virt:   &ContainerInfo{},
			},
			want: []string{
				"Containers/Virtualization:",
				"",
				"  Docker:",
				"    Running Containers: 1",
				"    Images: 2",
				"    Image List:",
				"      - nginx:latest",
				"      - redis:7",
				"",
				"  Virtualization: None detected (bare metal)",
			},
		},
		{
			name: "long image lists show only the count",
			report: containersReport{
				Docker: &ContainerInfo{Runtime: "docker", Images: len(manyImages), ImagesList: manyImages},
				Virt:   &ContainerInfo{},
			},
			want: []string{
				"Containers/Virtualization:",
				"",
				"  Docker:",
				"    Running Containers: 0",
				"    Images: 11",
				"",
				"  Virtualization: None detected (bare metal)",
			},
		},
		{
			name: "podman inside a virtual machine",
			report: containersReport{
				Podman: &ContainerInfo{Runtime: "podman", Running: 3},
				Virt:   &ContainerInfo{Virtualized: true, VirtType: "kvm"},
			},
			want: []string{
				"Containers/Virtualization:",
				"",
				"  Podman:",
				"    Running Containers: 3",
				"    Images: 0",
				"",
				"  Virtualization: kvm",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertText(t, formatContainersReport(tt.report), strings.Join(tt.want, "\n")+"\n")
		})
	}
}

// TestCheckContainerRuntimeMissing verifies an uninstalled CLI is reported
// as absent rather than as an empty runtime.
func TestCheckContainerRuntimeMissing(t *testing.T) {
	if info := checkContainerRuntime(t.Context(), "allbctl-no-such-container-cli"); info != nil {
		t.Errorf("checkContainerRuntime() = %+v, want nil for a missing CLI", info)
	}
}
