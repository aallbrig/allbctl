package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// `allbctl status` asks dozens of installed tools for their version and
// several package managers for what they have installed. Each answer costs a
// process, some of them a slow one, and none of them changes until the tool
// itself, or the state it reports on, does. So the answers are kept in the
// same on-disk cache as the update checks and are served from there for as
// long as the fingerprint they were obtained under still matches.
//
// A fingerprint is the tool's executable (path, size, modification time),
// the allbctl that interpreted the answer, and whatever cheap-to-read state
// the answer depends on (a directory of installed packages, a configuration
// file). Every answer also has a time to live, so a change no fingerprint
// catches is corrected by itself, and --refresh asks again at once.
const (
	// toolVersionTTL is how long the version an unchanged tool printed is
	// served from the cache.
	toolVersionTTL = 6 * time.Hour

	answerKindToolOutput = "tool-output"
)

// shimDirectory names the directory version managers (pyenv, rbenv, asdf,
// jenv, mise, scoop) keep their launchers in. A launcher never changes
// while the version it starts does, so its answers are not cached.
const shimDirectory = "shims"

// voltaDirectory is Volta's home; its launchers are in the "bin" below it.
const voltaDirectory = ".volta"

// redirectingEnvVars are the variables that make an unchanged launcher start
// a different installation of its tool.
var redirectingEnvVars = []string{"JAVA_HOME", "DEVELOPER_DIR", "GOROOT", "GOTOOLCHAIN", "RUSTUP_TOOLCHAIN"}

// selfFingerprint identifies the running allbctl. Answers are derived by its
// parsers, so a new allbctl does not trust what an older one cached.
var selfFingerprint = sync.OnceValue(func() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d|%d", info.Size(), info.ModTime().UnixNano())
})

// fileState fingerprints the files and directories at paths: whether each
// exists, its size and when it last changed. Adding an entry to a directory,
// or removing one, changes the directory's modification time. The result is
// a digest, so no path ends up in the cache.
func fileState(paths ...string) string {
	var b strings.Builder
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			fmt.Fprintf(&b, "%s|absent\n", path)
			continue
		}
		fmt.Fprintf(&b, "%s|%d|%d\n", path, info.Size(), info.ModTime().UnixNano())
	}
	return digest(b.String())
}

// digest shortens text to a fixed-length fingerprint.
func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

// redirectState fingerprints redirectingEnvVars.
func redirectState(getenv func(string) string) string {
	values := make([]string, 0, len(redirectingEnvVars))
	for _, name := range redirectingEnvVars {
		values = append(values, getenv(name))
	}
	return digest(strings.Join(values, "\x00"))
}

// isShim reports whether an executable fingerprint names a version
// manager's launcher.
func isShim(fingerprint string) bool {
	path, _, _ := strings.Cut(fingerprint, "|")
	if filepath.Base(filepath.Dir(filepath.Dir(path))) == voltaDirectory {
		return true
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if filepath.Base(dir) == shimDirectory {
			return true
		}
		if parent := filepath.Dir(dir); parent == dir {
			return false
		}
	}
}

// toolQuestion is a question whose answer only changes when the tool that
// is asked, or the state it reports on, changes.
type toolQuestion struct {
	// Kind and Name identify the question, e.g. the package count of "brew".
	Kind string
	Name string
	// Bin is the executable that is asked.
	Bin string
	// State fingerprints whatever else the answer depends on (see fileState).
	State string
	// TTL is how long the answer is served while the fingerprint matches.
	TTL time.Duration
	// FailureTTL is how long a failure to answer is remembered; 0 means
	// failedAnswerTTL.
	FailureTTL time.Duration
}

// cachedToolAnswer answers question from the cache when the tool and its
// state are unchanged, and otherwise asks. A tool that cannot be found, or
// that is a version manager's launcher, is asked every time.
func cachedToolAnswer[T any](ctx context.Context, question toolQuestion, ask func(ctx context.Context) (T, error)) (T, error) {
	fingerprint := executableFingerprint(question.Bin)
	if fingerprint == "" || isShim(fingerprint) {
		return ask(ctx)
	}
	query := answerQuery{
		Kind:       question.Kind,
		Name:       question.Name,
		Version:    strings.Join([]string{fingerprint, selfFingerprint(), redirectState(os.Getenv), question.State}, "|"),
		TTL:        question.TTL,
		FailureTTL: question.FailureTTL,
	}
	return cachedAnswerFor(ctx, updateAnswers, query, ask)
}

// versionCommandState fingerprints what a version command reads besides its
// executable. nvm and sdkman are shell scripts sourced by bash: bash does
// not change when they do.
//
// Many tools also pick the version they run from a file in the working
// directory or one of its parents (go.mod's toolchain line, rust-toolchain,
// global.json), so the answer is only valid where those files are the same.
func versionCommandState(argv []string) string {
	home := userHomeDir()
	paths := append(pinFilesOf(workingDirectory()), rustupState(home)...)
	if len(argv) > 0 && argv[0] == shellBash {
		paths = append(paths,
			filepath.Join(home, ".nvm", "nvm.sh"),
			filepath.Join(home, ".sdkman", "bin", "sdkman-init.sh"),
			filepath.Join(home, ".sdkman", "var", "version"),
		)
	}
	return fileState(paths...)
}

// rustupState lists the files that decide which toolchain rustup's
// launchers (rustc, cargo) start: the default toolchain, and the manifest
// every installed toolchain was last updated from.
func rustupState(home string) []string {
	rustup := filepath.Join(home, ".rustup")
	manifests, err := filepath.Glob(filepath.Join(rustup, "toolchains", "*", "lib", "rustlib", "multirust-channel-manifest.toml"))
	if err != nil {
		manifests = nil
	}
	return append([]string{filepath.Join(rustup, "settings.toml")}, manifests...)
}

// versionPinFileNames are the files a tool reads to decide which of its
// installed versions to run in a directory.
var versionPinFileNames = []string{
	"go.mod", "go.work", "rust-toolchain", "rust-toolchain.toml", "global.json",
	".tool-versions", ".nvmrc", ".node-version", ".python-version", ".ruby-version",
	".java-version", ".sdkmanrc", ".swift-version",
}

// workingDirectory is the directory allbctl was started in, or "".
func workingDirectory() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return dir
}

// pinFilesByDir remembers versionPinFiles per directory: one run asks for
// the same directory once per version command.
var pinFilesByDir sync.Map

// pinFilesOf is versionPinFiles, looked up once per directory and process.
func pinFilesOf(dir string) []string {
	if known, ok := pinFilesByDir.Load(dir); ok {
		if paths, isPaths := known.([]string); isPaths {
			return slices.Clone(paths)
		}
	}
	paths := versionPinFiles(dir)
	pinFilesByDir.Store(dir, paths)
	return slices.Clone(paths)
}

// versionPinFiles returns the version pin files that exist in dir and its
// parents, nearest first.
func versionPinFiles(dir string) []string {
	var found []string
	for dir != "" {
		for _, name := range versionPinFileNames {
			path := filepath.Join(dir, name)
			if _, err := os.Stat(path); err == nil {
				found = append(found, path)
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return found
}

// cachedVersionOutput runs a tool's version command and returns its standard
// output and standard error, like proc.CombinedOutput. The output of an
// unchanged tool is served from the cache; a failing command is asked again
// after failedAnswerTTL.
func cachedVersionOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	return cachedCommandOutput(ctx, probeCombined, name, args)
}

func cachedCommandOutput(ctx context.Context, stream, name string, args []string) ([]byte, error) {
	argv := append([]string{name}, args...)
	question := toolQuestion{
		Kind:  answerKindToolOutput,
		Name:  stream + " " + strings.Join(argv, " "),
		Bin:   name,
		State: versionCommandState(argv),
		TTL:   toolVersionTTL,
	}
	output, err := cachedToolAnswer(ctx, question, func(ctx context.Context) (string, error) {
		run := probeCombinedOutput
		if stream == probeStdout {
			run = probeOutput
		}
		out, err := run(ctx, name, args...)
		return string(out), err
	})
	return []byte(output), err
}
