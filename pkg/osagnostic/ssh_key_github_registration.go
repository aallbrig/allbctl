package osagnostic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/fatih/color"

	"github.com/aallbrig/allbctl/pkg/model"
)

const (
	// keygenTimeout bounds generating a 4096-bit RSA key pair.
	keygenTimeout = 2 * time.Minute
	// githubTimeout bounds one GitHub CLI call, which is a network round trip.
	githubTimeout = 30 * time.Second
)

// Reasons Validate reports an SSH key as not registered. Install decides
// what to do next based on which one it gets.
var (
	errSSHKeyInvalid          = errors.New("invalid SSH key format")
	errSSHKeyNotRegistered    = errors.New("SSH key not registered")
	errGitHubCLINotFound      = errors.New("gh executable not found on PATH")
	errGitHubNotAuthenticated = errors.New("not authenticated with GitHub CLI")
)

// SSHKeyGitHubRegistration ensures the user's public SSH key exists and is
// registered with their GitHub account, using the GitHub CLI.
type SSHKeyGitHubRegistration struct {
	// KeyPath is the public key file, e.g. ~/.ssh/id_rsa.pub.
	KeyPath string

	host host
}

// NewSSHKeyGitHubRegistration targets the default RSA public key in the
// current user's ~/.ssh directory.
func NewSSHKeyGitHubRegistration() *SSHKeyGitHubRegistration {
	return &SSHKeyGitHubRegistration{
		KeyPath: filepath.Join(homeDirectory(), ".ssh", "id_rsa.pub"),
		host:    defaultHost(),
	}
}

// Name returns the configuration's label.
func (s SSHKeyGitHubRegistration) Name() string {
	return "SSH Key GitHub Registration"
}

// Validate reports whether the public key exists and is listed among the
// authenticated GitHub user's SSH keys.
func (s SSHKeyGitHubRegistration) Validate(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	h := s.host.orDefault()

	if _, statErr := os.Stat(s.KeyPath); errors.Is(statErr, fs.ErrNotExist) {
		paint(out, color.FgRed, "SSH KEY NOT FOUND")
		fmt.Fprintf(out, " %s", s.KeyPath)
		return out, model.Explain("no public key at "+s.KeyPath, statErr)
	}

	if !h.lookPath("gh") {
		paint(out, color.FgRed, "GITHUB CLI NOT FOUND")
		out.WriteString(" (required for SSH key registration)")
		return out, errGitHubCLINotFound
	}

	publicKey, err := readPublicKey(s.KeyPath)
	if err != nil {
		if errors.Is(err, errSSHKeyInvalid) {
			paint(out, color.FgRed, "INVALID SSH KEY FORMAT")
		} else {
			paint(out, color.FgRed, "CANNOT READ SSH KEY")
		}
		return out, err
	}

	// Listing keys implicitly checks authentication. Combined output keeps
	// any warning gh prints on stderr alongside the key list.
	registered, listErr := h.run(ctx, githubTimeout, "gh", "ssh-key", "list")
	if listErr != nil {
		if _, exited := errors.AsType[*exec.ExitError](listErr); exited {
			// gh ran and refused: in practice, the user is not logged in.
			paint(out, color.FgYellow, "NOT AUTHENTICATED WITH GITHUB CLI")
			return out, fmt.Errorf("%w: %w", errGitHubNotAuthenticated, listErr)
		}
		paint(out, color.FgRed, "CANNOT LIST GITHUB SSH KEYS")
		return out, listErr
	}

	if !strings.Contains(string(registered), publicKey) {
		paint(out, color.FgYellow, "SSH KEY NOT REGISTERED WITH GITHUB")
		return out, errSSHKeyNotRegistered
	}

	paint(out, color.FgGreen, "SSH KEY REGISTERED WITH GITHUB")
	return out, nil
}

// readPublicKey returns the base64 key material from an OpenSSH public key
// file ("<type> <key> [comment]").
func readPublicKey(keyPath string) (string, error) {
	content, err := os.ReadFile(filepath.Clean(keyPath))
	if err != nil {
		return "", err
	}

	fields := strings.Fields(string(content))
	if len(fields) < 2 {
		return "", errSSHKeyInvalid
	}
	return fields[1], nil
}

// Install generates the key pair if it is missing and registers the public
// key with GitHub if it is not registered yet.
func (s SSHKeyGitHubRegistration) Install(ctx context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	h := s.host.orDefault()

	if err := s.generateKeyIfMissing(ctx, h, out); err != nil {
		return out, err
	}

	validateOut, validationErr := s.Validate(ctx)
	out.WriteString(validateOut.String() + "\n")

	switch {
	case validationErr == nil:
		return out, nil
	case errors.Is(validationErr, errSSHKeyNotRegistered):
		return out, s.register(ctx, h, out)
	case errors.Is(validationErr, errGitHubNotAuthenticated):
		out.WriteString("⚠️  Please authenticate with GitHub CLI first:\n")
		out.WriteString("   gh auth login\n")
	case errors.Is(validationErr, errGitHubCLINotFound):
		out.WriteString("❌ GitHub CLI is required for SSH key registration\n")
		out.WriteString("Please install GitHub CLI first\n")
	}
	return out, validationErr
}

func (s SSHKeyGitHubRegistration) generateKeyIfMissing(ctx context.Context, h host, out *bytes.Buffer) error {
	if _, statErr := os.Stat(s.KeyPath); !errors.Is(statErr, fs.ErrNotExist) {
		return nil
	}

	out.WriteString("Generating SSH key...\n")

	if err := os.MkdirAll(filepath.Dir(s.KeyPath), 0o700); err != nil {
		paint(out, color.FgRed, fmt.Sprintf("❌ Failed to create .ssh directory: %v\n", err))
		return err
	}

	privateKeyPath := strings.TrimSuffix(s.KeyPath, ".pub")
	_, err := h.run(ctx, keygenTimeout, "ssh-keygen", "-t", "rsa", "-b", "4096", "-f", privateKeyPath, "-N", "")
	if err != nil {
		paint(out, color.FgRed, fmt.Sprintf("❌ Failed to generate SSH key: %v\n", err))
		return err
	}

	paint(out, color.FgGreen, "✅ SSH key generated\n")
	return nil
}

func (s SSHKeyGitHubRegistration) register(ctx context.Context, h host, out *bytes.Buffer) error {
	out.WriteString("Registering SSH key with GitHub...\n")

	// The machine's hostname makes the key recognisable in GitHub settings.
	hostname, hostnameErr := h.hostname()
	if hostnameErr != nil || hostname == "" {
		hostname = "allbctl-generated"
	}

	output, err := h.run(ctx, githubTimeout, "gh", "ssh-key", "add", s.KeyPath, "--title", "allbctl-"+hostname)
	out.Write(output)

	if err != nil {
		paint(out, color.FgRed, fmt.Sprintf("❌ Failed to register SSH key: %v\n", err))
		return err
	}

	paint(out, color.FgGreen, "✅ SSH key registered with GitHub\n")
	return nil
}

// Uninstall only explains that the registration is not removed
// automatically.
func (s SSHKeyGitHubRegistration) Uninstall(_ context.Context) (*bytes.Buffer, error) {
	out := bytes.NewBufferString("")
	out.WriteString("❌ Cannot auto-uninstall SSH key registration - please remove manually from GitHub\n")
	return out, nil
}
