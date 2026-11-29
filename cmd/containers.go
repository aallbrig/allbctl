package cmd

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// maxListedImages is the most images a runtime may have for them to be
// listed individually; beyond that only the count is shown.
const maxListedImages = 10

// ContainersCmd prints container runtime and virtualization status.
var ContainersCmd = &cobra.Command{
	Use:   "containers",
	Short: "Display container and virtualization information",
	Long:  `Display information about containers (Docker, Podman) and virtualization status.`,
	Args:  noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.containers")
		defer span.End()
		if jsonRequested() {
			report := gatherContainersReport(ctx)
			recordContainersTelemetry(ctx, report)
			data := containersData(report)
			return emitJSON(cmd, outputschema.KindStatusContainers, &data)
		}
		PrintContainersInfo(ctx)
		return nil
	},
}

// ContainerInfo describes one container runtime, or (for the
// virtualization check) whether the host itself is a guest.
type ContainerInfo struct {
	Runtime     string
	Running     int
	Images      int
	ImagesList  []string
	Virtualized bool
	VirtType    string
}

// containersReport is everything `status containers` displays. A nil
// runtime entry means that runtime is not installed.
type containersReport struct {
	Docker *ContainerInfo
	Podman *ContainerInfo
	Virt   *ContainerInfo
}

// PrintContainersInfo prints Docker and Podman usage and whether the host
// is virtualized.
func PrintContainersInfo(ctx context.Context) {
	report := gatherContainersReport(ctx)
	fmt.Print(formatContainersReport(report))
	recordContainersTelemetry(ctx, report)
}

func gatherContainersReport(ctx context.Context) containersReport {
	return containersReport{
		Docker: checkContainerRuntime(ctx, "docker"),
		Podman: checkContainerRuntime(ctx, "podman"),
		Virt:   checkVirtualization(ctx),
	}
}

func recordContainersTelemetry(ctx context.Context, report containersReport) {
	docker, podman := report.Docker, report.Podman
	dockerAvailable, podmanAvailable := docker != nil, podman != nil
	if docker == nil {
		docker = &ContainerInfo{}
	}
	if podman == nil {
		podman = &ContainerInfo{}
	}

	telemetry.Logger.InfoContext(ctx, "status.containers",
		"docker_available", dockerAvailable,
		"docker_running", docker.Running,
		"docker_images", docker.Images,
		"podman_available", podmanAvailable,
		"podman_running", podman.Running,
		"podman_images", podman.Images,
		"virtualized", report.Virt.Virtualized,
		"virt_type", report.Virt.VirtType,
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Bool("containers.docker_available", dockerAvailable),
		attribute.Int("containers.docker_running", docker.Running),
		attribute.Bool("containers.podman_available", podmanAvailable),
		attribute.Int("containers.podman_running", podman.Running),
		attribute.Bool("containers.virtualized", report.Virt.Virtualized),
	)
}

// formatContainersReport renders the `status containers` output.
func formatContainersReport(report containersReport) string {
	var b strings.Builder
	b.WriteString("Containers/Virtualization:\n\n")

	writeContainerRuntime(&b, "Docker", report.Docker)
	writeContainerRuntime(&b, "Podman", report.Podman)

	if report.Virt != nil && report.Virt.Virtualized {
		fmt.Fprintf(&b, "  Virtualization: %s\n", report.Virt.VirtType)
	} else {
		b.WriteString("  Virtualization: None detected (bare metal)\n")
	}

	if report.Docker == nil && report.Podman == nil {
		b.WriteString("  No container runtimes detected\n")
	}
	return b.String()
}

func writeContainerRuntime(b *strings.Builder, title string, info *ContainerInfo) {
	if info == nil {
		return
	}
	fmt.Fprintf(b, "  %s:\n", title)
	fmt.Fprintf(b, "    Running Containers: %d\n", info.Running)
	fmt.Fprintf(b, "    Images: %d\n", info.Images)
	if len(info.ImagesList) > 0 && len(info.ImagesList) <= maxListedImages {
		b.WriteString("    Image List:\n")
		for _, img := range info.ImagesList {
			fmt.Fprintf(b, "      - %s\n", img)
		}
	}
	b.WriteString("\n")
}

// checkContainerRuntime reports the running containers and local images of
// a Docker-compatible CLI ("docker" or "podman"), or nil when the CLI is
// not installed. A CLI that is installed but cannot reach its daemon
// reports zeroes.
func checkContainerRuntime(ctx context.Context, cli string) *ContainerInfo {
	if !proc.Exists(cli) {
		return nil
	}

	info := &ContainerInfo{Runtime: cli}

	if out, err := proc.OutputString(ctx, cli, "ps", "-q"); err == nil {
		info.Running = len(outputLines(out))
	}

	if out, err := proc.OutputString(ctx, cli, "images", "--format", "{{.Repository}}:{{.Tag}}"); err == nil {
		info.ImagesList = outputLines(out)
		info.Images = len(info.ImagesList)
	}

	return info
}

// outputLines splits command output into lines, ignoring surrounding
// whitespace. Empty output yields no lines.
func outputLines(output string) []string {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil
	}
	return strings.Split(output, "\n")
}

// checkVirtualization reports whether the host is a virtual machine or
// container guest. Detection relies on systemd-detect-virt, so it is
// Linux-only; elsewhere the host is reported as not virtualized.
func checkVirtualization(ctx context.Context) *ContainerInfo {
	info := &ContainerInfo{Virtualized: false}

	if runtime.GOOS != goosLinux || !proc.Exists("systemd-detect-virt") {
		return info
	}

	// systemd-detect-virt exits non-zero when it prints "none".
	if virtType, err := proc.OutputString(ctx, "systemd-detect-virt"); err == nil {
		info.Virtualized, info.VirtType = parseDetectVirt(virtType)
	}

	return info
}

// parseDetectVirt interprets systemd-detect-virt output: the name of the
// virtualization technology, or "none" on bare metal.
func parseDetectVirt(output string) (virtualized bool, virtType string) {
	virtType = strings.TrimSpace(output)
	if virtType == "" || virtType == "none" {
		return false, ""
	}
	return true, virtType
}
