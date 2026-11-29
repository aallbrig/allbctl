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

// systemd unit states `status systemctl` counts.
const (
	unitStateRunning = "running"
	unitStateFailed  = "failed"
)

// SystemctlCmd prints running and failed systemd service counts.
var SystemctlCmd = &cobra.Command{
	Use:   "systemctl",
	Short: "Display systemd service status",
	Long:  `Display count of running system and user services, and any failed services.`,
	Args:  noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.systemctl")
		defer span.End()
		if jsonRequested() {
			data := gatherSystemctlData(ctx)
			return emitJSON(cmd, outputschema.KindStatusSystemctl, &data)
		}
		PrintSystemctlInfo(ctx)
		return nil
	},
}

// SystemctlInfo holds service counts for the system manager and for the
// current user's manager.
type SystemctlInfo struct {
	SystemRunning int
	SystemFailed  int
	UserRunning   int
	UserFailed    int
}

// systemctlBinary is the systemd control tool.
const systemctlBinary = "systemctl"

// systemctlNotice explains why there are no systemd services to report: the
// operating system has no systemd, or systemctl is not installed (as in most
// containers). It is empty when systemd can be queried.
func systemctlNotice(goos string, installed bool) string {
	switch {
	case goos != goosLinux:
		return notAvailableNotice(systemctlBinary, goos)
	case !installed:
		return notInstalledNotice(systemctlBinary)
	default:
		return ""
	}
}

// PrintSystemctlInfo prints the systemd service counts, or a one-line
// explanation when systemd is not available on this host.
func PrintSystemctlInfo(ctx context.Context) {
	if notice := systemctlNotice(runtime.GOOS, proc.Exists(systemctlBinary)); notice != "" {
		fmt.Println(notice)
		telemetry.Logger.InfoContext(ctx, "status.systemctl", "available", false, "reason", notice)
		return
	}

	info := gatherSystemctlInfo(ctx)
	fmt.Print(formatSystemctlInfo(info))

	telemetry.Logger.InfoContext(ctx, "status.systemctl",
		"available", true,
		"system_running", info.SystemRunning,
		"system_failed", info.SystemFailed,
		"user_running", info.UserRunning,
		"user_failed", info.UserFailed,
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Int("systemctl.system_running", info.SystemRunning),
		attribute.Int("systemctl.system_failed", info.SystemFailed),
		attribute.Int("systemctl.user_running", info.UserRunning),
		attribute.Int("systemctl.user_failed", info.UserFailed),
	)
}

// formatSystemctlInfo renders the `status systemctl` output.
func formatSystemctlInfo(info *SystemctlInfo) string {
	var b strings.Builder
	b.WriteString("Systemd Services:\n\n")
	b.WriteString("  System Services:\n")
	b.WriteString(formatServiceCounts(info.SystemRunning, info.SystemFailed))
	b.WriteString("\n")
	b.WriteString("  User Services:\n")
	b.WriteString(formatServiceCounts(info.UserRunning, info.UserFailed))
	return b.String()
}

func formatServiceCounts(running, failed int) string {
	if failed > 0 {
		return fmt.Sprintf("    Running: %d (%d failed)\n", running, failed)
	}
	return fmt.Sprintf("    Running: %d\n", running)
}

// gatherSystemctlInfo counts running and failed services for the system
// and user managers. A query that fails counts as zero.
func gatherSystemctlInfo(ctx context.Context) *SystemctlInfo {
	return &SystemctlInfo{
		SystemRunning: countServiceUnits(ctx, false, unitStateRunning),
		SystemFailed:  countServiceUnits(ctx, false, unitStateFailed),
		UserRunning:   countServiceUnits(ctx, true, unitStateRunning),
		UserFailed:    countServiceUnits(ctx, true, unitStateFailed),
	}
}

// countServiceUnits counts the service units in the given state, for the
// user manager when user is set and the system manager otherwise.
func countServiceUnits(ctx context.Context, user bool, state string) int {
	out, err := proc.OutputString(ctx, systemctlBinary, listUnitsArgs(user, state)...)
	if err != nil {
		return 0
	}
	return countUnitLines(out)
}

// listUnitsArgs builds the systemctl arguments that list service units in
// one state with no header, footer or pager.
func listUnitsArgs(user bool, state string) []string {
	var args []string
	if user {
		args = append(args, "--user")
	}
	return append(args, "list-units", "--type=service", "--state="+state, "--no-pager", "--no-legend")
}

// countUnitLines counts the units in `systemctl list-units --no-legend`
// output, which prints one unit per line.
func countUnitLines(output string) int {
	return len(outputLines(output))
}
