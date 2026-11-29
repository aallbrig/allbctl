package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOllamaAddress(t *testing.T) {
	tests := []struct {
		setting     string
		wantAddress string
		wantLocal   bool
	}{
		{"", "127.0.0.1:11434", true},
		{"  ", "127.0.0.1:11434", true},
		{"127.0.0.1", "127.0.0.1:11434", true},
		{"127.0.0.1:8080", "127.0.0.1:8080", true},
		{"localhost:11434", "localhost:11434", true},
		{"http://localhost:11435", "localhost:11435", true},
		{"[::1]:11434", "[::1]:11434", true},
		// What a server is told to bind to; the client reaches it here.
		{"0.0.0.0", "127.0.0.1:11434", true},
		{"0.0.0.0:8080", "127.0.0.1:8080", true},
		{"gpu-box.example.test", "gpu-box.example.test:11434", false},
		{"https://ollama.example.test", "ollama.example.test:11434", false},
		{"192.0.2.40:11434", "192.0.2.40:11434", false},
		{"http://", "", false},
	}
	for _, tt := range tests {
		address, local := ollamaAddress(tt.setting)
		if address != tt.wantAddress || local != tt.wantLocal {
			t.Errorf("ollamaAddress(%q) = %q, %v; want %q, %v", tt.setting, address, local, tt.wantAddress, tt.wantLocal)
		}
	}
}

// fakeOllama is a machine with an ollama on PATH that lists one model per
// manifest file in the home's model directory, the way the real server
// does, and fails when its server is stopped.
type fakeOllama struct {
	t       *testing.T
	home    string
	logFile string
	stopped string
	// serving is what the machine answers when asked whether the server
	// listens.
	serving bool
	env     map[string]string
}

func newFakeOllama(t *testing.T) *fakeOllama {
	t.Helper()
	logFile := fakeScriptOnPath(t, mgrOllama, "")
	dir := filepath.Dir(logFile)
	machine := &fakeOllama{
		t: t, home: t.TempDir(), logFile: logFile, stopped: filepath.Join(dir, "stopped"),
		serving: true, env: map[string]string{},
	}
	manifests := machine.manifests()
	fakeExecutable(t, dir, mgrOllama, "#!/bin/sh\n"+
		"echo \"$*\" >> '"+logFile+"'\n"+
		"[ -e '"+machine.stopped+"' ] && { echo 'Error: could not connect to ollama server, run \"ollama serve\" to start it' >&2; exit 1; }\n"+
		"echo 'NAME ID SIZE MODIFIED'\n"+
		"[ -d '"+manifests+"' ] || exit 0\n"+
		"find '"+manifests+"' -type f | while read -r manifest; do echo \"$manifest a80c4f17acd5 2.0 GB 3 days ago\"; done\n")
	return machine
}

func (m *fakeOllama) manifests() string {
	return filepath.Join(m.home, ".ollama", "models", "manifests")
}

// pull adds the manifest of a model.
func (m *fakeOllama) pull(model, tag string) {
	m.t.Helper()
	writeTestFile(m.t, filepath.Join(m.manifests(), "registry.example.test", "library", model, tag), `{"schemaVersion":2}`)
}

// remove deletes the manifest of a model.
func (m *fakeOllama) remove(model, tag string) {
	m.t.Helper()
	if err := os.Remove(filepath.Join(m.manifests(), "registry.example.test", "library", model, tag)); err != nil {
		m.t.Fatal(err)
	}
}

// serve starts or stops the server.
func (m *fakeOllama) serve(running bool) {
	m.t.Helper()
	m.serving = running
	if running {
		if err := os.Remove(m.stopped); err != nil && !os.IsNotExist(err) {
			m.t.Fatal(err)
		}
		return
	}
	writeTestFile(m.t, m.stopped, "")
}

func (m *fakeOllama) host() packageStateHost {
	host := sampleStateHost(m.home, m.t.TempDir(), m.env)
	host.listening = func(string) bool { return m.serving }
	return host
}

func (m *fakeOllama) timesAsked() int {
	m.t.Helper()
	return countLinesOf(m.t, m.logFile)
}

func TestOllamaModelCount_IsServedUntilTheModelsOrTheServerChange(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	machine := newFakeOllama(t)
	count := func() int {
		t.Helper()
		// A new run of allbctl each time.
		updateAnswers = answerCacheIn(dir, clock, false)
		return packageCountOn(t.Context(), mgrOllama, machine.host())
	}
	expect := func(step string, wantCount, wantAsked int) {
		t.Helper()
		if got := count(); got != wantCount {
			t.Errorf("%s: %d models, want %d", step, got, wantCount)
		}
		if got := machine.timesAsked(); got != wantAsked {
			t.Fatalf("%s: ollama was run %d times so far, want %d", step, got, wantAsked)
		}
	}

	machine.pull("llama3.2", "latest")
	machine.pull("qwen2.5-coder", "7b")
	expect("first run", 2, 1)
	expect("second run", 2, 1)
	expect("third run", 2, 1)

	// A model whose name is that of a directory scans usually skip.
	machine.pull("build", "latest")
	expect("after pulling a model", 3, 2)
	expect("and again", 3, 2)

	machine.remove("qwen2.5-coder", "7b")
	expect("after removing a model", 2, 3)

	// Without its server ollama cannot list anything, whatever is on disk.
	machine.serve(false)
	expect("server stopped", 0, 4)
	expect("server still stopped", 0, 4)

	machine.serve(true)
	expect("server started again", 2, 5)
	expect("and again", 2, 5)

	// Whatever the fingerprint says, the count is not kept forever.
	clock.Advance(packageCountTTL + time.Minute)
	expect("after the count expired", 2, 6)

	updateAnswers = answerCacheIn(dir, clock, true)
	if got := packageCountOn(t.Context(), mgrOllama, machine.host()); got != 2 || machine.timesAsked() != 7 {
		t.Errorf("--refresh: %d models after %d runs of ollama, want 2 after 7", got, machine.timesAsked())
	}
}

func TestOllamaModelCount_IsAskedEveryTimeWithoutManifestsToGoBy(t *testing.T) {
	tests := []struct {
		name  string
		setup func(machine *fakeOllama)
	}{
		{"no models directory", func(*fakeOllama) {}},
		{"a server on another machine", func(machine *fakeOllama) {
			machine.pull("llama3.2", "latest")
			machine.env["OLLAMA_HOST"] = "gpu-box.example.test:11434"
		}},
		{"a host setting that cannot be read", func(machine *fakeOllama) {
			machine.pull("llama3.2", "latest")
			machine.env["OLLAMA_HOST"] = "http://"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newTestClock()
			dir := useUpdateAnswers(t, clock)
			machine := newFakeOllama(t)
			tt.setup(machine)

			for range 3 {
				updateAnswers = answerCacheIn(dir, clock, false)
				packageCountOn(t.Context(), mgrOllama, machine.host())
			}
			if got := machine.timesAsked(); got != 3 {
				t.Errorf("ollama was run %d times in three runs, want every time", got)
			}
			if cached := cacheFileContents(t, dir); len(cached) != 0 {
				t.Errorf("%d answers were cached, want none", len(cached))
			}
		})
	}
}

func TestOllamaModelCount_FollowsOLLAMA_MODELS(t *testing.T) {
	clock := newTestClock()
	dir := useUpdateAnswers(t, clock)
	machine := newFakeOllama(t)
	elsewhere := filepath.Join(t.TempDir(), "models")
	machine.env["OLLAMA_MODELS"] = elsewhere
	manifest := filepath.Join(elsewhere, "manifests", "registry.example.test", "library", "llama3.2", "latest")
	writeTestFile(t, manifest, `{"schemaVersion":2}`)

	state := func() string {
		t.Helper()
		got, ok := ollamaModelState(t.Context(), machine.host())
		if !ok {
			t.Fatal("ollamaModelState() found no manifests under OLLAMA_MODELS")
		}
		return got
	}
	before := state()
	if strings.Contains(before, elsewhere) || strings.Contains(before, "llama3.2") {
		t.Errorf("the fingerprint %q names a path or a model; it must be a digest", before)
	}
	writeTestFile(t, filepath.Join(filepath.Dir(filepath.Dir(manifest)), "phi4", "latest"), `{"schemaVersion":2}`)
	if state() == before {
		t.Error("a new manifest under OLLAMA_MODELS does not change the fingerprint")
	}

	updateAnswers = answerCacheIn(dir, clock, false)
	packageCountOn(t.Context(), mgrOllama, machine.host())
	for _, content := range cacheFileContents(t, dir) {
		if strings.Contains(content, "llama3.2") || strings.Contains(content, "phi4") {
			t.Errorf("the cache names a model; only the count is kept:\n%s", content)
		}
	}
}
