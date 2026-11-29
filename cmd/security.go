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

	"github.com/aallbrig/allbctl/pkg/proc"
	"github.com/aallbrig/allbctl/pkg/telemetry"
)

// sshFingerprintDisplayLen is how much of an SSH key fingerprint is shown
// before it is elided.
const sshFingerprintDisplayLen = 20

// SecurityCmd prints the SSH, GPG and kernel-keyring key inventory.
var SecurityCmd = &cobra.Command{
	Use:   "security",
	Short: "Display security and authentication status",
	Long:  `Display information about SSH keys, GPG keys, and kernel keyring.`,
	Run: func(cmd *cobra.Command, _ []string) {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.security")
		defer span.End()
		PrintSecurityInfo(ctx)
	},
}

// SecurityInfo lists the public identifiers of the keys available to the
// user. It never holds private key material.
type SecurityInfo struct {
	// SSHKeys has one "bits fingerprint comment" line per agent identity.
	SSHKeys []string
	// GPGKeys has one "algo/keyid - uid" line per public key.
	GPGKeys []string
	// KeyringInfo summarizes the Linux user keyring; empty when it has no keys.
	KeyringInfo string
}

// PrintSecurityInfo prints the keys loaded in the SSH agent, the GPG
// public keys and, on Linux, the user keyring summary.
func PrintSecurityInfo(ctx context.Context) {
	info := gatherSecurityInfo(ctx)
	fmt.Print(formatSecurityInfo(info, runtime.GOOS == goosLinux))

	telemetry.Logger.InfoContext(ctx, "status.security",
		"ssh_key_count", len(info.SSHKeys),
		"gpg_key_count", len(info.GPGKeys),
		"keyring_info", info.KeyringInfo,
	)
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.Int("security.ssh_keys", len(info.SSHKeys)),
		attribute.Int("security.gpg_keys", len(info.GPGKeys)),
	)
}

// formatSecurityInfo renders the `status security` output. The kernel
// keyring section only exists on Linux, so it is opt-in.
func formatSecurityInfo(info *SecurityInfo, showKeyring bool) string {
	var b strings.Builder
	b.WriteString("Security/Authentication Status:\n\n")

	b.WriteString("  SSH Keys (loaded in agent):\n")
	writeKeyList(&b, info.SSHKeys, "No keys loaded")
	b.WriteString("\n")

	b.WriteString("  GPG Keys:\n")
	writeKeyList(&b, info.GPGKeys, "No GPG keys found")
	b.WriteString("\n")

	if !showKeyring {
		return b.String()
	}

	b.WriteString("  Kernel Keyring:\n")
	if info.KeyringInfo == "" {
		b.WriteString("    No keys in user keyring\n")
		return b.String()
	}
	for line := range strings.SplitSeq(info.KeyringInfo, "\n") {
		if strings.TrimSpace(line) != "" {
			fmt.Fprintf(&b, "    %s\n", line)
		}
	}
	return b.String()
}

func writeKeyList(b *strings.Builder, keys []string, emptyMessage string) {
	if len(keys) == 0 {
		fmt.Fprintf(b, "    %s\n", emptyMessage)
		return
	}
	for _, key := range keys {
		fmt.Fprintf(b, "    - %s\n", key)
	}
}

// gatherSecurityInfo queries ssh-add, gpg and (on Linux) keyctl. A tool
// that is missing or fails contributes nothing.
func gatherSecurityInfo(ctx context.Context) *SecurityInfo {
	info := &SecurityInfo{
		SSHKeys: []string{},
		GPGKeys: []string{},
	}

	if out, ok := toolOutput(ctx, "ssh-add", "-l"); ok {
		info.SSHKeys = parseSSHAddList(out)
	}
	// gpg creates its home directory and starts a background daemon the
	// first time it runs. A read-only status command must not do that, so
	// gpg is only asked when the user already has a GnuPG home.
	if gnupgHome.exists() {
		if out, ok := toolOutput(ctx, "gpg", "--list-keys", "--keyid-format", "SHORT"); ok {
			info.GPGKeys = parseGPGKeyList(out)
		}
	}
	if runtime.GOOS == goosLinux {
		if out, ok := toolOutput(ctx, "keyctl", "show", "@u"); ok {
			info.KeyringInfo = parseKeyctlShow(out)
		}
	}

	return info
}

// toolOutput runs an optional tool and reports whether it was installed
// and exited successfully.
func toolOutput(ctx context.Context, name string, args ...string) (string, bool) {
	if !proc.Exists(name) {
		return "", false
	}
	out, err := proc.OutputString(ctx, name, args...)
	return out, err == nil
}

// parseSSHAddList turns `ssh-add -l` output into display lines. Each input
// line is "bits fingerprint comment (type)"; the fingerprint is shortened.
func parseSSHAddList(output string) []string {
	keys := []string{}
	for _, line := range outputLines(output) {
		if line == "" || strings.Contains(line, "has no identities") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		fingerprint := fields[1]
		if len(fingerprint) > sshFingerprintDisplayLen {
			fingerprint = fingerprint[:sshFingerprintDisplayLen] + "..."
		}
		keys = append(keys, fmt.Sprintf("%s %s %s", fields[0], fingerprint, strings.Join(fields[2:], " ")))
	}
	return keys
}

// parseGPGKeyList turns `gpg --list-keys --keyid-format SHORT` output into
// one "algo/keyid - uid" line per key, pairing each "pub" line with the
// first "uid" line that follows it.
func parseGPGKeyList(output string) []string {
	keys := []string{}
	currentKey := ""
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)

		// "pub   rsa4096/KEYID 2024-01-01 [SC]"
		if strings.HasPrefix(line, "pub ") {
			if fields := strings.Fields(line); len(fields) >= 2 {
				currentKey = fields[1]
			}
			continue
		}

		// "uid           [ultimate] Name <email>"
		if !strings.HasPrefix(line, "uid ") || currentKey == "" {
			continue
		}
		if _, uid, found := strings.Cut(line, "]"); found {
			keys = append(keys, fmt.Sprintf("%s - %s", currentKey, strings.TrimSpace(uid)))
			currentKey = ""
		}
	}
	return keys
}

// parseKeyctlShow summarizes `keyctl show @u` output as a key count, or ""
// when the keyring holds no keys. Key rows contain "type: description";
// the "Keyring" header row does not count.
func parseKeyctlShow(output string) string {
	keyCount := 0
	for _, line := range outputLines(output) {
		if strings.Contains(line, ":") && !strings.Contains(line, "Keyring") {
			keyCount++
		}
	}
	if keyCount == 0 {
		return ""
	}
	return fmt.Sprintf("%d keys in user keyring", keyCount)
}
