package cmd

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"testing"
)

func Test_FormatPackageManagers(t *testing.T) {
	groups := []packageManagerGroup{
		{Label: "System", Managers: []toolVersion{{Label: "apt", Version: "2.8.3"}, {Label: "snap"}}},
		{Label: "Language"},
		{Label: "Runtime", Managers: []toolVersion{{Label: "npm", Version: "10.8.2 → 11.0.0"}}},
		{Label: "Infrastructure", Managers: []toolVersion{{Label: "VBoxManage", Version: "7.0.14r161095"}}},
	}
	want := "  System:         apt (2.8.3), snap\n" +
		"  Runtime:        npm (10.8.2 → 11.0.0)\n" +
		"  Infrastructure: VBoxManage (7.0.14r161095)\n"
	if got := formatPackageManagers(groups); got != want {
		t.Errorf("formatPackageManagers() =\n%s\nwant\n%s", got, want)
	}

	if got := formatPackageManagers(nil); got != "" {
		t.Errorf("formatPackageManagers(nil) = %q, want empty", got)
	}
}

func Test_DetectManagers(t *testing.T) {
	present := func() bool { return true }
	absent := func() bool { return false }
	// Versions are read concurrently, so the requests are recorded under a
	// lock. An empty version keeps the test off the update checker.
	var (
		mu    sync.Mutex
		asked []string
	)
	getVersion := func(_ context.Context, key string) string {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, key)
		return ""
	}
	categories := []managerCategory{
		{Label: "First", GetVersion: getVersion, Specs: []managerSpec{
			{Key: "status-test-alpha", Label: "Alpha", Present: present},
			{Key: "status-test-beta", Label: "Beta", Present: absent},
			{Key: "status-test-gamma", Label: "Gamma", Present: present},
		}},
		{Label: "Empty", GetVersion: getVersion, Specs: []managerSpec{
			{Key: "status-test-delta", Label: "Delta", Present: absent},
		}},
		{Label: "Last", GetVersion: getVersion, Specs: []managerSpec{
			{Key: "status-test-epsilon", Label: "Epsilon", Present: present},
		}},
	}

	got := detectManagers(t.Context(), categories)
	want := []packageManagerGroup{
		{Label: "First", Managers: []toolVersion{{Label: "Alpha"}, {Label: "Gamma"}}},
		{Label: "Empty"},
		{Label: "Last", Managers: []toolVersion{{Label: "Epsilon"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("detectManagers() = %+v, want %+v", got, want)
	}

	slices.Sort(asked)
	if wantAsked := []string{"status-test-alpha", "status-test-epsilon", "status-test-gamma"}; !reflect.DeepEqual(asked, wantAsked) {
		t.Errorf("versions requested for %v, want %v", asked, wantAsked)
	}
}

func Test_DetectManagers_KeepsSpecOrderWhateverFinishesFirst(t *testing.T) {
	present := func() bool { return true }
	// The first manager only answers once the second one has, so the
	// completion order is the reverse of the display order.
	secondDone := make(chan struct{})
	getVersion := func(ctx context.Context, key string) string {
		if key == "status-test-slow" {
			select {
			case <-secondDone:
			case <-ctx.Done():
			}
			return ""
		}
		close(secondDone)
		return ""
	}

	got := detectManagers(t.Context(), []managerCategory{{Label: "Group", GetVersion: getVersion, Specs: []managerSpec{
		{Key: "status-test-slow", Label: "Slow", Present: present},
		{Key: "status-test-fast", Label: "Fast", Present: present},
	}}})
	want := []packageManagerGroup{{Label: "Group", Managers: []toolVersion{{Label: "Slow"}, {Label: "Fast"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("detectManagers() = %+v, want %+v", got, want)
	}
}

func Test_ManagerSpecTables(t *testing.T) {
	seen := make(map[string]bool)
	check := func(specs []managerSpec) {
		for _, spec := range specs {
			if spec.Key == "" || spec.Label == "" || len(spec.Bins) == 0 || len(spec.Args) == 0 {
				t.Errorf("incomplete manager spec: %+v", spec)
			}
			if seen[spec.Key] {
				t.Errorf("manager key %q is registered twice", spec.Key)
			}
			seen[spec.Key] = true
		}
	}
	check(versionManagerSpecs)
	check(runtimeManagerSpecs)
	check(infrastructureManagerSpecs)
	for _, specs := range systemManagerSpecs {
		check(specs)
	}

	// Every rule must belong to a registered manager, or it could never apply.
	for key := range packageManagerVersionRules {
		if _, ok := findPackageManagerSpec(key); !ok {
			t.Errorf("package manager version rule for unregistered manager %q", key)
		}
	}
	for key := range versionManagerVersionRules {
		if _, ok := findManagerSpec(key, versionManagerSpecs); !ok {
			t.Errorf("version manager rule for unregistered manager %q", key)
		}
	}
}

func Test_FindManagerSpec(t *testing.T) {
	spec, ok := findManagerSpec("pip", runtimeManagerSpecs)
	if !ok {
		t.Fatal("pip should be a registered runtime package manager")
	}
	if want := []string{"pip3", "pip"}; !reflect.DeepEqual(spec.Bins, want) {
		t.Errorf("pip executables = %v, want %v (pip3 preferred)", spec.Bins, want)
	}

	if _, ok := findManagerSpec("pip", versionManagerSpecs); ok {
		t.Error("pip should not be found among the version managers")
	}
	if _, ok := findManagerSpec("unknown-manager-xyz", runtimeManagerSpecs, versionManagerSpecs); ok {
		t.Error("an unknown manager should not be found")
	}

	for _, key := range []string{"apt", "brew", "winget", "go", "vboxmanage"} {
		if _, ok := findPackageManagerSpec(key); !ok {
			t.Errorf("findPackageManagerSpec(%q) found nothing; system managers must resolve on every OS", key)
		}
	}
	if _, ok := findPackageManagerSpec("nvm"); ok {
		t.Error("nvm is a version manager, not a package manager")
	}
}

func Test_ManagerSpecExecutable(t *testing.T) {
	spec := managerSpec{Key: "x", Label: "x", Bins: []string{"status-test-no-such-binary-a", "status-test-no-such-binary-b"}}
	if got := spec.executable(); got != "" {
		t.Errorf("executable() = %q, want empty for binaries that do not exist", got)
	}
	if spec.installed() {
		t.Error("installed() should be false when no executable exists")
	}
	if got := managerVersionOutput(t.Context(), spec); got != "" {
		t.Errorf("managerVersionOutput() = %q, want empty when no executable exists", got)
	}

	spec.Present = func() bool { return true }
	if !spec.installed() {
		t.Error("installed() should follow Present when it is set")
	}
}
