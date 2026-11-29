package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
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
	Args:  noArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := commandContext(cmd)
		ctx, span := otel.Tracer("github.com/aallbrig/allbctl").Start(ctx, "status.security")
		defer span.End()
		if jsonRequested() {
			data := gatherSecurityData(ctx)
			return emitJSON(cmd, outputschema.KindStatusSecurity, &data)
		}
		PrintSecurityInfo(ctx)
		return nil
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

	// The same keys, field by field, for the JSON output.
	SSHAgentKeys  []sshAgentKey
	GPGPublicKeys []gpgPublicKey
	KeyringKeys   int

	// Why a tool gave no answer (it timed out or failed); empty when it
	// answered. Shown in place of "no keys", which would be a guess.
	SSHNotice     string
	GPGNotice     string
	KeyringNotice string

	// How asking each tool went: one of the output.Probe… values.
	SSHStatus     string
	GPGStatus     string
	KeyringStatus string
}

// The tools `status security` asks.
const (
	sshAddBinary = "ssh-add"
	gpgBinary    = "gpg"
)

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
	writeKeyList(&b, info.SSHKeys, cmp.Or(info.SSHNotice, "No keys loaded"))
	b.WriteString("\n")

	b.WriteString("  GPG Keys:\n")
	writeKeyList(&b, info.GPGKeys, cmp.Or(info.GPGNotice, "No GPG keys found"))
	b.WriteString("\n")

	if !showKeyring {
		return b.String()
	}

	b.WriteString("  Kernel Keyring:\n")
	if info.KeyringInfo == "" {
		fmt.Fprintf(&b, "    %s\n", cmp.Or(info.KeyringNotice, "No keys in user keyring"))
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

// securityProbeTimeout bounds each key-inventory tool. They answer from
// local state in milliseconds; one that takes longer is stuck (gpg waiting
// on a stale keybox lock, ssh-add on an agent that stopped answering), and
// waiting out the general proc deadline would only delay the notice.
const securityProbeTimeout = 2 * time.Second

// gpgListKeysArgs lists the public keys without side effects: --batch and
// --no-tty keep gpg off the terminal, --no-autostart stops it launching
// gpg-agent, keyboxd or dirmngr, and --no-auto-check-trustdb stops it
// rewriting the trust database.
var gpgListKeysArgs = []string{
	"--batch", "--no-tty", "--no-autostart", "--no-auto-check-trustdb",
	"--list-keys", "--keyid-format", "SHORT",
}

// gnupgKeyrings are the public keyring stores gpg reads. A GnuPG home
// with none of them has no keys, and gpg would create one when asked.
var gnupgKeyrings = []string{"pubring.kbx", "pubring.gpg", "public-keys.d"}

// securityHost is what the key inventory needs from the machine; tests
// replace it with fixed answers.
type securityHost struct {
	goos string
	// installed reports whether a tool is on PATH.
	installed func(tool string) bool
	// run returns a tool's standard output.
	run func(ctx context.Context, name string, args ...string) (string, error)
	// sshAgentReachable reports whether there is an agent for ssh-add to ask.
	sshAgentReachable func() bool
	// gnupgKeyringPresent reports whether the user already has a GnuPG
	// public keyring.
	gnupgKeyringPresent func() bool
	// timeout bounds each tool.
	timeout time.Duration
}

func localSecurityHost() securityHost {
	return securityHost{
		goos:                hostGOOS,
		installed:           proc.Exists,
		run:                 proc.OutputString,
		sshAgentReachable:   func() bool { return sshAgentReachable(hostGOOS, os.Getenv) },
		gnupgKeyringPresent: func() bool { return gnupgHome.contains(gnupgKeyrings...) },
		timeout:             securityProbeTimeout,
	}
}

// sshAgentReachable reports whether ssh-add has an agent to talk to. On
// Windows the OpenSSH agent listens on a fixed named pipe; elsewhere it is
// the socket SSH_AUTH_SOCK names, and without one ssh-add can only fail.
func sshAgentReachable(goos string, getenv func(string) string) bool {
	if goos == goosWindows {
		return true
	}
	socket := getenv("SSH_AUTH_SOCK")
	if socket == "" {
		return false
	}
	_, err := os.Stat(socket)
	return err == nil
}

// securityProbe is one tool the key inventory asks.
type securityProbe struct {
	tool string
	args []string
	// ready is false when the tool's prerequisite is absent: there is
	// nothing to list, and running it anyway could create state.
	ready bool
	// answeredDespiteFailure reports whether output from a failed run is
	// still a complete answer; nil when a failure never is.
	answeredDespiteFailure func(out string) bool
	// record stores the tool's answer, or the reason there is none.
	record func(info *SecurityInfo, answer probeAnswer)
}

// sshAddHasNoIdentities recognizes an agent that answered with an empty
// list: `ssh-add -l` then prints "The agent has no identities." and exits 1.
func sshAddHasNoIdentities(out string) bool {
	return strings.Contains(out, "has no identities")
}

func (h securityHost) probes() []securityProbe {
	probes := []securityProbe{
		{
			tool: sshAddBinary, args: []string{"-l"}, ready: h.sshAgentReachable(),
			answeredDespiteFailure: sshAddHasNoIdentities,
			record: func(info *SecurityInfo, answer probeAnswer) {
				info.SSHKeys = parseSSHAddList(answer.out)
				info.SSHAgentKeys = parseSSHAgentKeys(answer.out)
				info.SSHNotice, info.SSHStatus = answer.notice, answer.status
			},
		},
		{
			tool: gpgBinary, args: gpgListKeysArgs, ready: h.gnupgKeyringPresent(),
			record: func(info *SecurityInfo, answer probeAnswer) {
				info.GPGKeys = parseGPGKeyList(answer.out)
				info.GPGPublicKeys = parseGPGPublicKeys(answer.out)
				info.GPGNotice, info.GPGStatus = answer.notice, answer.status
			},
		},
	}
	if h.goos == goosLinux {
		probes = append(probes, securityProbe{
			tool: "keyctl", args: []string{"show", "@u"}, ready: true,
			record: func(info *SecurityInfo, answer probeAnswer) {
				info.KeyringInfo = parseKeyctlShow(answer.out)
				info.KeyringKeys = countKeyringKeys(answer.out)
				info.KeyringNotice, info.KeyringStatus = answer.notice, answer.status
			},
		})
	}
	return probes
}

// probeAnswer is what one tool said, or why it said nothing.
type probeAnswer struct {
	out string
	// status is how asking went: one of the output.Probe… values.
	status string
	// notice explains a probe that did not complete; empty otherwise.
	notice string
}

// ask runs one probe under the per-probe deadline. A tool that is missing
// or not ready has nothing to list; one that had to be stopped or that
// failed says so, because "no keys" would be a guess.
func (h securityHost) ask(ctx context.Context, probe securityProbe) probeAnswer {
	if !h.installed(probe.tool) {
		return probeAnswer{status: output.ProbeNotInstalled}
	}
	if !probe.ready {
		return probeAnswer{status: output.ProbeNotConfigured}
	}
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	out, err := h.run(ctx, probe.tool, probe.args...)
	switch {
	case errors.Is(err, proc.ErrTimeout):
		return probeAnswer{status: output.ProbeTimedOut, notice: timedOutNotice(probe.tool, h.timeout)}
	case err == nil, probe.answeredDespiteFailure != nil && probe.answeredDespiteFailure(out):
		return probeAnswer{out: out, status: output.ProbeOK}
	}
	return probeAnswer{status: output.ProbeError, notice: failedNotice(probe.tool)}
}

// gatherSecurityInfo queries ssh-add, gpg and (on Linux) keyctl.
func gatherSecurityInfo(ctx context.Context) *SecurityInfo {
	return localSecurityHost().gather(ctx)
}

// gather asks every tool at the same time, so the slowest one sets the
// duration rather than their sum.
func (h securityHost) gather(ctx context.Context) *SecurityInfo {
	info := &SecurityInfo{KeyringStatus: output.ProbeUnsupported}
	probes := h.probes()
	answers := mapConcurrently(ctx, len(probes), probes, h.ask)
	for i, probe := range probes {
		probe.record(info, answers[i])
	}
	return info
}

// parseSSHAddList turns `ssh-add -l` output into display lines. Each input
// line is "bits fingerprint comment (type)"; the fingerprint is shortened.
func parseSSHAddList(output string) []string {
	parsed := parseSSHAgentKeys(output)
	keys := make([]string, 0, len(parsed))
	for _, key := range parsed {
		keys = append(keys, key.String())
	}
	return keys
}

// sshAgentKey is one identity listed by `ssh-add -l`.
type sshAgentKey struct {
	Bits string
	// Fingerprint is shortened to sshFingerprintDisplayLen characters; the
	// full fingerprint is never kept.
	Fingerprint string
	// Comment is the rest of the line: the key's comment and, in
	// parentheses, its type.
	Comment string
}

func (k sshAgentKey) String() string {
	return fmt.Sprintf("%s %s %s", k.Bits, k.Fingerprint, k.Comment)
}

// parseSSHAgentKeys reads the identities in `ssh-add -l` output.
func parseSSHAgentKeys(output string) []sshAgentKey {
	var keys []sshAgentKey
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
		keys = append(keys, sshAgentKey{Bits: fields[0], Fingerprint: fingerprint, Comment: strings.Join(fields[2:], " ")})
	}
	return keys
}

// gpgPublicKey is one key listed by `gpg --list-keys`.
type gpgPublicKey struct {
	// Key is "algo/keyid", as gpg prints it.
	Key    string
	UserID string
}

func (k gpgPublicKey) String() string {
	return fmt.Sprintf("%s - %s", k.Key, k.UserID)
}

// parseGPGKeyList turns `gpg --list-keys --keyid-format SHORT` output into
// one "algo/keyid - uid" line per key, pairing each "pub" line with the
// first "uid" line that follows it.
func parseGPGKeyList(output string) []string {
	parsed := parseGPGPublicKeys(output)
	keys := make([]string, 0, len(parsed))
	for _, key := range parsed {
		keys = append(keys, key.String())
	}
	return keys
}

// parseGPGPublicKeys reads the keys in `gpg --list-keys --keyid-format
// SHORT` output.
func parseGPGPublicKeys(output string) []gpgPublicKey {
	var keys []gpgPublicKey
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
			keys = append(keys, gpgPublicKey{Key: currentKey, UserID: strings.TrimSpace(uid)})
			currentKey = ""
		}
	}
	return keys
}

// parseKeyctlShow summarizes `keyctl show @u` output as a key count, or ""
// when the keyring holds no keys. Key rows contain "type: description";
// the "Keyring" header row does not count.
func parseKeyctlShow(output string) string {
	keyCount := countKeyringKeys(output)
	if keyCount == 0 {
		return ""
	}
	return quantity(keyCount, "key") + " in user keyring"
}

// countKeyringKeys counts the key rows of `keyctl show @u` output.
func countKeyringKeys(output string) int {
	keyCount := 0
	for _, line := range outputLines(output) {
		if strings.Contains(line, ":") && !strings.Contains(line, "Keyring") {
			keyCount++
		}
	}
	return keyCount
}
