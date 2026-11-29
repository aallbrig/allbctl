package cmd

import (
	"context"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aallbrig/allbctl/pkg/fsscan"
)

// `ollama list` asks the Ollama server which models it has. The server
// keeps one manifest file per model and tag below its models directory, so
// the number of models only changes when that tree does. Two things the
// tree does not tell are covered separately: whether the server is running
// (the list fails when it is not) is part of the fingerprint, and a server
// on another machine has its manifests there, so it is asked every time.
const (
	// ollamaDefaultAddress is where the Ollama server listens unless
	// OLLAMA_HOST says otherwise.
	ollamaDefaultAddress = "127.0.0.1:11434"
	ollamaDefaultPort    = "11434"
	// ollamaDialTimeout bounds the check that a local server is listening.
	ollamaDialTimeout = 200 * time.Millisecond
	// ollamaManifestScanBudget bounds reading the manifest tree, which has
	// one small file per model and tag.
	ollamaManifestScanBudget = time.Second
	// ollamaManifestDepth is how deep manifests are:
	// <registry>/<namespace>/<model>/<tag>, and room for a registry path.
	ollamaManifestDepth = 8
	// ollamaServiceModels is where the Linux package's service user keeps
	// its models.
	ollamaServiceModels = "/usr/share/ollama/.ollama/models"
)

// ollamaAddress returns the address `ollama list` talks to, and whether it
// is on this machine. OLLAMA_HOST is a host, a host:port or a URL.
func ollamaAddress(hostSetting string) (address string, local bool) {
	setting := strings.TrimSpace(hostSetting)
	if setting == "" {
		return ollamaDefaultAddress, true
	}
	if !strings.Contains(setting, "://") {
		setting = "http://" + setting
	}
	parsed, err := url.Parse(setting)
	if err != nil || parsed.Hostname() == "" {
		return "", false
	}

	host, port := parsed.Hostname(), parsed.Port()
	if port == "" {
		port = ollamaDefaultPort
	}
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return net.JoinHostPort(host, port), true
	case "0.0.0.0", "::":
		// The address a server binds to; a client reaches it locally.
		return net.JoinHostPort("127.0.0.1", port), true
	default:
		return net.JoinHostPort(host, port), false
	}
}

// listening reports whether something accepts TCP connections at address.
func listening(address string) bool {
	conn, err := (&net.Dialer{Timeout: ollamaDialTimeout}).Dial("tcp", address)
	if err != nil {
		return false
	}
	return conn.Close() == nil
}

// ollamaManifestFiles lists the manifest files of the Ollama models on this
// machine. ok is false when there is no manifest tree to read, or it could
// not be read completely.
func ollamaManifestFiles(ctx context.Context, host packageStateHost) (files []string, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, ollamaManifestScanBudget)
	defer cancel()

	roots := []string{
		filepath.Join(host.envOr("OLLAMA_MODELS", filepath.Join(host.home, ".ollama", "models")), "manifests"),
		filepath.Join(ollamaServiceModels, "manifests"),
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) || len(existingPaths(root)) == 0 {
			continue
		}
		// Every file, in every directory: a model may be called "build".
		found, complete := fsscan.FindByExtension(ctx, root, []string{""},
			fsscan.Options{MaxDepth: ollamaManifestDepth, SkipDirs: map[string]struct{}{}})
		if !complete {
			return nil, false
		}
		files = append(files, root)
		files = append(files, found[""]...)
		ok = true
	}
	slices.Sort(files)
	return files, ok
}

// ollamaModelState fingerprints what the answer of `ollama list` depends
// on: the manifest of every model, and whether the server is running. ok is
// false when the answer cannot be fingerprinted and has to be asked for.
func ollamaModelState(ctx context.Context, host packageStateHost) (state string, ok bool) {
	address, local := ollamaAddress(host.getenv("OLLAMA_HOST"))
	if !local {
		return "", false
	}
	manifests, ok := ollamaManifestFiles(ctx, host)
	if !ok {
		return "", false
	}
	serving := "stopped"
	if host.listening(address) {
		serving = "serving"
	}
	return fileState(manifests...) + "|" + serving, true
}
