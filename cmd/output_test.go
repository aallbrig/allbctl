package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/aallbrig/allbctl/pkg/languages"
	"github.com/aallbrig/allbctl/pkg/model"
	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
	"github.com/aallbrig/allbctl/pkg/redact"
)

// mustMatchSchema encodes data as a document of kind and fails the test
// when it does not validate against the kind's embedded schema. It returns
// the document for further assertions.
func mustMatchSchema(t *testing.T, kind outputschema.Kind, data any) string {
	t.Helper()

	meta := output.Meta{
		GeneratedAt:    time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC),
		AllbctlVersion: "1.2.3",
		Host:           output.Host{OS: "linux", Arch: "amd64"},
	}
	encoded, err := output.Encode(kind, meta, data)
	if err != nil {
		t.Fatalf("Encode(%s): %v", kind, err)
	}
	if err := outputschema.Validate(kind, encoded); err != nil {
		t.Fatalf("%v\n%s", err, encoded)
	}
	return string(encoded)
}

func TestOutputFormatAcceptsOnlyKnownFormats(t *testing.T) {
	format := outputFormat(outputText)

	for _, value := range []string{outputJSON, outputText} {
		if err := format.Set(value); err != nil || format.String() != value {
			t.Errorf("Set(%q) = %v, value %q; want it accepted", value, err, format.String())
		}
	}
	for _, value := range []string{"yaml", "JSON", "", "json "} {
		if err := format.Set(value); err == nil {
			t.Errorf("Set(%q) was accepted", value)
		}
	}
	if format.String() != outputText {
		t.Errorf("a rejected value changed the format to %q", format.String())
	}
}

// TestOutputFlagIsOnEveryReadOnlyCommand pins where --output exists: on
// every command that reports, and on none that changes the machine.
func TestOutputFlagIsOnEveryReadOnlyCommand(t *testing.T) {
	hasFlag := func(cmd *cobra.Command) bool {
		return cmd.Flags().Lookup(outputFlagName) != nil ||
			cmd.PersistentFlags().Lookup(outputFlagName) != nil ||
			cmd.InheritedFlags().Lookup(outputFlagName) != nil
	}

	with := slices.Concat(
		[]*cobra.Command{StatusCmd, versionCmd, bootstrapStatusCmd},
		StatusCmd.Commands(),
		CloudNativeCmd.Commands(),
	)
	for _, cmd := range with {
		if !hasFlag(cmd) {
			t.Errorf("%q has no --%s flag", cmd.CommandPath(), outputFlagName)
		}
	}

	for _, cmd := range []*cobra.Command{rootCmd, UpdateCmd, BootstrapCmd, bootstrapInstallCmd, bootstrapResetCmd, schemaCmd} {
		if hasFlag(cmd) {
			t.Errorf("%q must not have a --%s flag", cmd.CommandPath(), outputFlagName)
		}
	}

	flag := StatusCmd.PersistentFlags().Lookup(outputFlagName)
	if flag.Shorthand != "o" || flag.DefValue != outputText {
		t.Errorf("--output: shorthand %q, default %q; want -o and %q", flag.Shorthand, flag.DefValue, outputText)
	}
}

func TestEmitJSONWritesOneDocumentToStdout(t *testing.T) {
	var stdout, stderr bytes.Buffer
	cmd := &cobra.Command{Use: "fake"}
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	if err := emitJSON(cmd, outputschema.KindVersion, &output.VersionData{Version: "1.2.3", Commit: "abc1234"}); err != nil {
		t.Fatalf("emitJSON: %v", err)
	}
	if stderr.Len() != 0 {
		t.Errorf("emitJSON wrote to stderr: %q", stderr.String())
	}
	if err := outputschema.Validate(outputschema.KindVersion, stdout.Bytes()); err != nil {
		t.Errorf("%v\n%s", err, stdout.String())
	}

	decoder := json.NewDecoder(&stdout)
	var document output.Document
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}
	if decoder.More() {
		t.Error("stdout holds more than one document")
	}
	if document.AllbctlVersion != Version || document.Host.OS != hostGOOS {
		t.Errorf("envelope = %+v, want this binary's version and platform", document)
	}
	if _, err := time.Parse("2006-01-02T15:04:05Z", document.GeneratedAt); err != nil {
		t.Errorf("generatedAt = %q, want an RFC 3339 UTC timestamp", document.GeneratedAt)
	}
}

func TestUpdateData(t *testing.T) {
	if got := updateData(nil); got != nil {
		t.Errorf("updateData(nil) = %v, want nil", got)
	}
	if got := updateData(&UpdateInfo{Current: "1.0", Available: "1.0"}); got != nil {
		t.Errorf("an update to the same version = %v, want nil", got)
	}
	if got := updateData(&UpdateInfo{Current: "1.0"}); got != nil {
		t.Errorf("an update without a version = %v, want nil", got)
	}
	got := updateData(&UpdateInfo{Current: "20.0", Available: "22.0", IsLTS: true})
	if got == nil || got.Version != "22.0" || !got.LTS {
		t.Errorf("updateData = %+v, want 22.0 (LTS)", got)
	}
}

func TestLeadingNumbers(t *testing.T) {
	if got := leadingFloat("5.18 GHz"); got == nil || *got != 5.18 {
		t.Errorf(`leadingFloat("5.18 GHz") = %v`, got)
	}
	if got := leadingInt("-52 dBm"); got == nil || *got != -52 {
		t.Errorf(`leadingInt("-52 dBm") = %v`, got)
	}
	for _, text := range []string{"", "N/A", "fast"} {
		if leadingFloat(text) != nil || leadingInt(text) != nil {
			t.Errorf("%q must not parse as a number", text)
		}
	}
}

func TestRuntimesData(t *testing.T) {
	probed := []RuntimeInfo{
		{Name: "Python", Version: "Python 3.12.3", Category: categoryLanguage},
		{Name: "Ruby", Category: categoryLanguage},
		{Name: "pyenv", Version: "pyenv 2.4.0", Category: categoryVersionManager},
		{Name: steamName, Version: steamInstalled, Category: categoryGaming},
	}
	updates := toolUpdates{
		{Name: "Python", Version: "3.12.3"}: {Current: "3.12.3", Available: "3.13.1"},
	}

	data := runtimesData(probed, updates)
	mustMatchSchema(t, outputschema.KindStatusRuntimes, &data)

	if len(data.Runtimes) != len(probed) {
		t.Fatalf("got %d runtimes, want every probed runtime (%d), installed or not", len(data.Runtimes), len(probed))
	}
	python, ruby, steam := data.Runtimes[0], data.Runtimes[1], data.Runtimes[3]
	if !python.Installed || python.Version == nil || *python.Version != "3.12.3" || python.Update == nil || python.Update.Version != "3.13.1" {
		t.Errorf("Python = %+v, want installed 3.12.3 with an update to 3.13.1", python)
	}
	if ruby.Installed || ruby.Version != nil || ruby.Update != nil {
		t.Errorf("Ruby = %+v, want not installed, without version or update", ruby)
	}
	if !steam.Installed || steam.Version != nil || steam.Category != output.CategoryGaming {
		t.Errorf("Steam = %+v, want installed without a version", steam)
	}

	empty := runtimesData(nil, nil)
	mustMatchSchema(t, outputschema.KindStatusRuntimes, &empty)
}

// The categories the code uses must be the ones the schema enumerates.
func TestRuntimeCategoriesMatchTheContract(t *testing.T) {
	for internal, contract := range map[string]string{
		categoryLanguage:       output.CategoryLanguage,
		categoryVersionManager: output.CategoryVersionManager,
		categoryGaming:         output.CategoryGaming,
	} {
		if internal != contract {
			t.Errorf("category %q differs from the documented %q", internal, contract)
		}
	}
	for _, check := range standardRuntimeChecks() {
		data := runtimesData([]RuntimeInfo{{Name: check.Name, Category: check.Category}}, nil)
		mustMatchSchema(t, outputschema.KindStatusRuntimes, &data)
	}
}

func TestAIAgentsData(t *testing.T) {
	detected := []AIAgent{{Name: "claude", Version: "2.0.1"}, {Name: agentOllama}}
	updates := toolUpdates{{Name: "claude", Version: "2.0.1"}: {Current: "2.0.1", Available: "2.1.0"}}

	tools := aiAgentsData(aiAgentNames, detected, updates)
	if len(tools) != len(aiAgentNames) {
		t.Fatalf("got %d agents, want all %d known ones", len(tools), len(aiAgentNames))
	}
	for _, tool := range tools {
		switch tool.Name {
		case "claude":
			if !tool.Installed || tool.Version == nil || tool.Update == nil {
				t.Errorf("claude = %+v, want installed with a version and an update", tool)
			}
		case agentOllama:
			if !tool.Installed || tool.Version != nil {
				t.Errorf("ollama = %+v, want installed without a version", tool)
			}
		default:
			if tool.Installed || tool.Version != nil || tool.Update != nil {
				t.Errorf("%s = %+v, want not installed", tool.Name, tool)
			}
		}
	}
}

func TestPackageManagersData(t *testing.T) {
	detections := []managerDetection{
		{Category: "system", Spec: managerSpec{Key: managerBrew, Label: "homebrew"}, Installed: true, Version: "4.4.0"},
		{Category: "language", Spec: cliManager(managerPyenv)},
		{Category: "runtime", Spec: cliManager(managerNpm), Installed: true, Version: "10.2.4"},
		{Category: "infrastructure", Spec: managerSpec{Key: managerVBoxManage, Label: "VBoxManage"}},
	}
	updates := toolUpdates{{Name: managerNpm, Version: "10.2.4"}: {Current: "10.2.4", Available: "11.0.0"}}

	managers := packageManagersData(detections, updates)
	status := output.StatusData{PackageManagers: managers, CPU: output.CPU{Architecture: "amd64"}}
	status.Projects = projectsData(projectsOverview{}, false, projectsQuery{})
	mustMatchSchema(t, outputschema.KindStatus, &status)

	if managers[0].Name != "homebrew" || !managers[0].Installed || managers[0].Category != output.ManagerSystem {
		t.Errorf("managers[0] = %+v, want the installed system manager under its display name", managers[0])
	}
	if managers[2].Update == nil || managers[2].Update.Version != "11.0.0" {
		t.Errorf("npm = %+v, want its update looked up by key", managers[2])
	}
	if managers[1].Installed || managers[1].Version != nil {
		t.Errorf("pyenv = %+v, want not installed", managers[1])
	}
}

// Every category label of this platform must lower-case to an enum member.
func TestPackageManagerCategoriesMatchTheContract(t *testing.T) {
	known := []string{output.ManagerSystem, output.ManagerLanguage, output.ManagerRuntime, output.ManagerInfrastructure}
	for _, category := range packageManagerCategories() {
		if !slices.Contains(known, strings.ToLower(category.Label)) {
			t.Errorf("category %q has no counterpart in the output contract", category.Label)
		}
	}
}

func TestPackagesData(t *testing.T) {
	reports := []packageReport{
		{Manager: mgrNpm, Installed: true, Listing: "/usr/lib\n├── corepack@0.24.0\r\n└── npm@10.2.4", UpdateCount: 1},
		{Manager: mgrOllama, Installed: true, Listing: "NAME ID SIZE MODIFIED\nexample:latest abc 1GB now"},
		{Manager: mgrPipx, Installed: true, Listing: errorRunningPrefix + " pipx list: exit status 1", UpdateCount: 4},
		{Manager: mgrCargo, Installed: true, UpdateCount: 2},
		{Manager: mgrVagrant},
	}

	summary := packagesData(reports, false)
	mustMatchSchema(t, outputschema.KindStatusPackages, &summary)

	managers := summary.Managers
	npm, ollama, pipx, cargo, vagrant := managers[0], managers[1], managers[2], managers[3], managers[4]
	if npm.PackageCount != 2 || npm.UpdatesAvailable != 1 || npm.Unit != unitPackages || len(npm.Listing) != 0 {
		t.Errorf("npm = %+v, want 2 packages, 1 update and no listing", npm)
	}
	if ollama.Unit != unitModels || ollama.PackageCount != 1 {
		t.Errorf("ollama = %+v, want 1 model", ollama)
	}
	if !pipx.Installed || pipx.PackageCount != 0 || pipx.UpdatesAvailable != 0 {
		t.Errorf("pipx = %+v: a failed listing counts nothing and reports no updates", pipx)
	}
	if cargo.UpdatesAvailable != 0 {
		t.Errorf("cargo = %+v: a manager with no packages reports no updates", cargo)
	}
	if vagrant.Installed || vagrant.Unit != unitVMs || vagrant.QueryCommand == "" {
		t.Errorf("vagrant = %+v, want not installed, with its unit and query command", vagrant)
	}

	detailed := packagesData(reports, true)
	mustMatchSchema(t, outputschema.KindStatusPackages, &detailed)
	want := []string{"/usr/lib", "├── corepack@0.24.0", "└── npm@10.2.4"}
	if !slices.Equal(detailed.Managers[0].Listing, want) {
		t.Errorf("listing = %q, want %q", detailed.Managers[0].Listing, want)
	}
	if len(detailed.Managers[2].Listing) != 0 {
		t.Errorf("the error message of a failed listing must not be passed off as a listing: %q", detailed.Managers[2].Listing)
	}
}

// Every manager of the registry must produce a valid entry, on every
// operating system: units and names are a closed set in the schema.
func TestEveryPackageManagerMatchesTheContract(t *testing.T) {
	for _, goos := range []string{goosLinux, goosDarwin, goosWindows} {
		var reports []packageReport
		for _, manager := range hostPackageManagers(goos) {
			reports = append(reports, packageReport{Manager: manager})
		}
		if len(reports) == 0 {
			t.Fatalf("no package managers apply to %s", goos)
		}
		data := packagesData(reports, true)
		mustMatchSchema(t, outputschema.KindStatusPackages, &data)
	}
}

func TestGatherPackageReportsOnlyAsksInstalledManagers(t *testing.T) {
	probes := packageProbes{
		list: func(_ context.Context, manager string) string {
			if manager == mgrGem {
				t.Error("a manager that is not installed was asked for its packages")
			}
			return "one\ntwo"
		},
		updates: func(context.Context, string) int { return 3 },
	}
	installed := func(manager string) bool { return manager != mgrGem }

	reports := gatherPackageReports(t.Context(), []string{mgrNpm, mgrGem}, installed, probes)
	if len(reports) != 2 || reports[0].Manager != mgrNpm || reports[1].Manager != mgrGem {
		t.Fatalf("reports = %+v, want one per manager, in order", reports)
	}
	if !reports[0].Installed || reports[0].Listing != "one\ntwo" || reports[0].UpdateCount != 3 {
		t.Errorf("npm = %+v, want its listing and update count", reports[0])
	}
	if reports[1].Installed || reports[1].Listing != "" || reports[1].UpdateCount != 0 {
		t.Errorf("gem = %+v, want an empty report", reports[1])
	}
}

func TestProjectsData(t *testing.T) {
	modified := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.FixedZone("UTC+2", 2*60*60))
	overview := projectsOverview{
		Total: 3,
		Repos: []RepoInfo{
			{
				Path: "/home/dev/src/example-app", ModTime: modified, Dirty: true,
				DirtyReasons:     DirtyUncommittedChanges | DirtyUnpushedCommits | DirtyNoUpstream | DirtyCIFailed | DirtyCIPending,
				RemoteRepo:       "example-org/example-app",
				StatusOutput:     "On branch main\n\tmodified:   main.go\n\nno changes added to commit\n",
				UncommittedFiles: 1, UntrackedFiles: 2, UnpushedCommits: 3,
				CIStatus:  ciFailure,
				CIChecks:  []CICheck{{Name: "test", Conclusion: ciFailure}, {Name: "deploy"}},
				Languages: []languages.LanguageBreakdown{{Name: "Go", Size: 900, Percent: 90}},
			},
			{Path: "/home/dev/src/clean", ModTime: modified, CIStatus: ciSuccess},
			{Path: "/home/dev/src/scratch", ModTime: modified},
		},
	}

	all := projectsData(overview, true, projectsQuery{Mode: projectsModeSummary})
	mustMatchSchema(t, outputschema.KindStatusProjects, &all)
	if all.Filter != output.FilterAll || all.TotalCount != 3 || all.DirtyCount != 1 || len(all.Repositories) != 3 {
		t.Errorf("all = %+v, want every repository", all)
	}

	repo := all.Repositories[0]
	wantReasons := []string{
		output.DirtyUncommittedChanges, output.DirtyUnpushedCommits, output.DirtyNoUpstream,
		output.DirtyCIFailed, output.DirtyCIPending,
	}
	if !slices.Equal(repo.DirtyReasons, wantReasons) {
		t.Errorf("dirtyReasons = %v, want %v", repo.DirtyReasons, wantReasons)
	}
	if repo.ModifiedAt != "2026-01-01T10:00:00Z" {
		t.Errorf("modifiedAt = %q, want the time in UTC", repo.ModifiedAt)
	}
	if !slices.Equal(repo.StatusLines, []string{"On branch main", "modified:   main.go"}) {
		t.Errorf("statusLines = %q, want the changed files without git's hints", repo.StatusLines)
	}
	if repo.CIChecks[1].Conclusion != nil || *repo.CIChecks[0].Conclusion != ciFailure {
		t.Errorf("ciChecks = %+v, want a null conclusion for the running check", repo.CIChecks)
	}
	if scratch := all.Repositories[2]; scratch.CIStatus != output.CINone || scratch.Remote != nil {
		t.Errorf("scratch = %+v, want ciStatus none and no remote", scratch)
	}

	dirty := projectsData(overview, true, projectsQuery{Mode: projectsModeDirty})
	mustMatchSchema(t, outputschema.KindStatusProjects, &dirty)
	if dirty.Filter != output.FilterDirty || len(dirty.Repositories) != 1 || dirty.TotalCount != 3 {
		t.Errorf("dirty = %+v, want one listed repository out of three", dirty)
	}

	clean := projectsData(overview, true, projectsQuery{Mode: projectsModeClean, Limit: 1})
	mustMatchSchema(t, outputschema.KindStatusProjects, &clean)
	if clean.Filter != output.FilterClean || len(clean.Repositories) != 1 || clean.DirtyCount != 1 {
		t.Errorf("clean --limit 1 = %+v, want one listed repository", clean)
	}

	missing := projectsData(projectsOverview{Problem: srcDirName + ": no such directory"}, false, projectsQuery{Mode: projectsModeAll})
	document := mustMatchSchema(t, outputschema.KindStatusProjects, &missing)
	if missing.DirectoryExists || !strings.Contains(document, `"repositories": []`) {
		t.Errorf("a missing ~/src must be reported as such with no repositories:\n%s", document)
	}
}

// Every DirtyReason bit must have a name in the contract.
func TestEveryDirtyReasonHasAName(t *testing.T) {
	var named DirtyReason
	for _, known := range dirtyReasonNames {
		named |= known.reason
	}
	everything := DirtyUncommittedChanges | DirtyUnpushedCommits | DirtyNoUpstream | DirtyCIFailed | DirtyCIPending
	if named != everything || len(dirtyReasonNames) != len(everything.Labels()) {
		t.Errorf("dirtyReasonNames covers %b, want every reason (%b)", named, everything)
	}
}

func TestDatabasesDataRedactsAndListsEveryDatabase(t *testing.T) {
	const secret = "unit-test-sentinel-secret"
	names := []string{dbPostgres, "sqlite3", "redis"}
	detected := []*DatabaseInfo{
		{
			Name:          dbPostgres,
			ClientBinary:  "/usr/bin/psql",
			ClientVersion: "psql (PostgreSQL) 16.6",
			ServerBinary:  "/usr/lib/postgresql/16/bin/postgres",
			ServerVersion: "postgres (PostgreSQL) 16.6",
			IsRunning:     true,
			EnvVars: map[string]string{
				"PGPASSWORD":   secret,
				"PGHOST":       "db.example.test",
				"POSTGRES_URL": "postgres://app:" + secret + "@db.example.test/app",
			},
		},
		{
			Name: "sqlite3", ClientBinary: "/usr/bin/sqlite3", ClientVersion: "3.45.1 2024-01-30",
			DatabaseFiles: []string{"/home/dev/src/example-app/dev.db"},
		},
		nil,
	}
	updates := toolUpdates{{Name: dbPostgres, Version: "16.6"}: {Current: "16.6", Available: "17.2"}}

	detailed := databasesData(names, detected, updates, true)
	document := mustMatchSchema(t, outputschema.KindStatusDatabases, &detailed)
	if strings.Contains(document, secret) {
		t.Fatalf("a credential reached the JSON output:\n%s", document)
	}

	postgres, sqlite, redis := detailed.Databases[0], detailed.Databases[1], detailed.Databases[2]
	wantEnv := []output.EnvVar{
		{Name: "PGHOST", Value: "db.example.test"},
		{Name: "PGPASSWORD", Value: redact.Mask, Redacted: true},
		{Name: "POSTGRES_URL", Value: "postgres://app:" + redact.Mask + "@db.example.test/app", Redacted: true},
	}
	if !slices.Equal(postgres.Environment, wantEnv) {
		t.Errorf("environment = %+v\nwant          %+v", postgres.Environment, wantEnv)
	}
	if !postgres.Running || *postgres.Version != "16.6" || postgres.Update.Version != "17.2" ||
		postgres.Server == nil || *postgres.Server.Path != "/usr/lib/postgresql/16/bin/postgres" || *postgres.Server.Version != "16.6" {
		t.Errorf("postgres = %+v (server %+v)", postgres, postgres.Server)
	}
	if sqlite.Server != nil || sqlite.FileCount != 1 || len(sqlite.Files) != 1 || *sqlite.Version != "3.45.1" {
		t.Errorf("sqlite3 = %+v, want no server and its one file", sqlite)
	}
	if redis.Installed || redis.Client.Binary != "redis-cli" || redis.Client.Path != nil ||
		redis.Server == nil || redis.Server.Binary != "redis-server" || redis.Server.Path != nil {
		t.Errorf("redis = %+v (server %+v), want it listed as not installed", redis, redis.Server)
	}

	summary := databasesData(names, detected, updates, false)
	document = mustMatchSchema(t, outputschema.KindStatusDatabases, &summary)
	if len(summary.Databases[0].Environment) != 0 || len(summary.Databases[1].Files) != 0 || summary.Databases[1].FileCount != 1 {
		t.Errorf("without --detail there is no environment and no file list, only the count:\n%s", document)
	}
}

// A server that is not on PATH keeps its bare name in DatabaseInfo; that
// must not be reported as a path.
func TestDatabaseServerNotOnPath(t *testing.T) {
	info := &DatabaseInfo{Name: "mysql", ClientBinary: "/usr/bin/mysql", ServerBinary: "mysqld"}
	data := databaseData("mysql", databaseConfigs["mysql"], info, nil, false)
	if data.Server == nil || data.Server.Path != nil || data.Server.Version != nil || data.Version != nil {
		t.Errorf("server = %+v, version = %v; want a server without path or version", data.Server, data.Version)
	}
}

func TestEveryKnownDatabaseMatchesTheContract(t *testing.T) {
	names := knownDatabaseNames()
	data := databasesData(names, make([]*DatabaseInfo, len(names)), nil, true)
	mustMatchSchema(t, outputschema.KindStatusDatabases, &data)
}

func TestGatherDatabasesDataRejectsAnUnknownName(t *testing.T) {
	_, err := gatherDatabasesData(t.Context(), "definitely-not-a-database", false)
	if !isUsageError(err) {
		t.Errorf("err = %v, want the usage error of the text output", err)
	}
}

func TestNetworkData(t *testing.T) {
	details := &NetworkDetails{
		Interfaces: []InterfaceInfo{
			{Name: "lo", IP: "127.0.0.1", Status: ifaceStatusUp, IsLoopback: true},
			{Name: "wlan0", IP: "192.0.2.10", Status: ifaceStatusUp},
			{Name: "wg0", IP: "198.51.100.2", Status: ifaceStatusUp, IsVPN: true, Gateway: "198.51.100.1"},
			{Name: "eth0", Status: ifaceStatusDown},
		},
		VPNActive:      true,
		DefaultGateway: "192.0.2.1",
		DNSServers:     []string{"192.0.2.53"},
		VPNDNSServers:  []string{"198.51.100.53"},
		PublicIP:       "203.0.113.7",
		InternetOK:     true,
		WiFiDetails: &WiFiInfo{
			SSID: "example-wifi", Frequency: "5.18 GHz", Standard: "802.11ac/ax",
			Signal: "-52 dBm", Quality: "Good", Speed: "866.7 Mbps",
		},
	}
	details.PrimaryIface = &details.Interfaces[1]
	details.VPNInterface = &details.Interfaces[2]

	data := networkData(details)
	mustMatchSchema(t, outputschema.KindStatusNetwork, &data)

	wifi := data.WiFi
	if wifi == nil || *wifi.FrequencyGHz != 5.18 || *wifi.SignalDBm != -52 || *wifi.SpeedMbps != 866.7 || *wifi.Quality != "good" {
		t.Errorf("wifi = %+v, want the measurements as numbers", wifi)
	}
	if *data.PrimaryInterface != "wlan0" || !data.Interfaces[1].Primary || data.Interfaces[0].Primary {
		t.Errorf("primary interface = %v, interfaces = %+v", data.PrimaryInterface, data.Interfaces)
	}
	if *data.VPN.Interface != "wg0" || *data.VPN.Gateway != "198.51.100.1" {
		t.Errorf("vpn = %+v", data.VPN)
	}
	if down := data.Interfaces[3]; down.Up || down.IPv4 != nil {
		t.Errorf("eth0 = %+v, want down without an address", down)
	}

	offline := networkData(&NetworkDetails{DefaultGateway: statusUnknown, WiFiDetails: &WiFiInfo{SSID: "example-wifi"}})
	document := mustMatchSchema(t, outputschema.KindStatusNetwork, &offline)
	if offline.DefaultGateway != nil || offline.PrimaryInterface != nil || offline.WiFi.Quality != nil {
		t.Errorf("an unknown value must be null:\n%s", document)
	}
}

// Every quality wifiSignalQuality can produce must be in the schema's enum.
func TestEveryWiFiQualityMatchesTheContract(t *testing.T) {
	for _, dBm := range []int{-40, -55, -65, -90} {
		data := networkData(&NetworkDetails{WiFiDetails: &WiFiInfo{SSID: "example-wifi", Quality: wifiSignalQuality(dBm)}})
		mustMatchSchema(t, outputschema.KindStatusNetwork, &data)
	}
}

func TestContainersData(t *testing.T) {
	report := containersReport{
		Docker: &ContainerInfo{Runtime: "docker", Running: 2, Images: 1, ImagesList: []string{"example/app:latest"}},
		Virt:   &ContainerInfo{Virtualized: true, VirtType: "kvm"},
	}
	data := containersData(report)
	mustMatchSchema(t, outputschema.KindStatusContainers, &data)

	if len(data.Runtimes) != 2 || !data.Runtimes[0].Installed || data.Runtimes[0].RunningContainers != 2 {
		t.Errorf("runtimes = %+v, want docker installed with 2 running", data.Runtimes)
	}
	if podman := data.Runtimes[1]; podman.Name != "podman" || podman.Installed {
		t.Errorf("podman = %+v, want it listed as not installed", podman)
	}
	if !data.Virtualization.Virtualized || *data.Virtualization.Type != "kvm" {
		t.Errorf("virtualization = %+v", data.Virtualization)
	}

	bare := containersData(containersReport{Virt: &ContainerInfo{}})
	mustMatchSchema(t, outputschema.KindStatusContainers, &bare)
	if bare.Virtualization.Virtualized || bare.Virtualization.Type != nil {
		t.Errorf("bare metal = %+v", bare.Virtualization)
	}
}

func TestSecurityData(t *testing.T) {
	sshAdd := "256 SHA256:EXAMPLEexampleEXAMPLEexampleEXAMPLEexample0 dev@dev-laptop (ED25519)\n" +
		"4096 SHA256:OTHERexampleOTHERexampleOTHERexample00000 /home/dev/.ssh/id example (RSA)\n" +
		"x SHA256:short comment-only\n"
	gpg := "pub   rsa4096/0A1B2C3D 2024-01-01 [SC]\n" +
		"uid         [ultimate] Dev Example <dev@example.test>\n" +
		"pub   4E5F6A7B 2024-01-01 [SC]\n" +
		"uid         [ultimate] Other Example <other@example.test>\n"

	info := &SecurityInfo{
		SSHAgentKeys:  parseSSHAgentKeys(sshAdd),
		GPGPublicKeys: parseGPGPublicKeys(gpg),
		KeyringKeys:   3,
		SSHStatus:     output.ProbeOK,
		GPGStatus:     output.ProbeOK,
		KeyringStatus: output.ProbeOK,
	}
	data := securityData(info)
	document := mustMatchSchema(t, outputschema.KindStatusSecurity, &data)

	if strings.Contains(document, "EXAMPLEexampleEXAMPLEexampleEXAMPLE") {
		t.Errorf("the full fingerprint reached the JSON output; the text output shortens it:\n%s", document)
	}
	first, second, third := data.SSHAgent.Keys[0], data.SSHAgent.Keys[1], data.SSHAgent.Keys[2]
	if *first.Bits != 256 || first.Comment != "dev@dev-laptop" || *first.Type != "ED25519" ||
		first.Fingerprint != "SHA256:EXAMPLEexampl..." {
		t.Errorf("first key = %+v", first)
	}
	if second.Comment != "/home/dev/.ssh/id example" || *second.Type != "RSA" {
		t.Errorf("second key = %+v, want a comment with spaces and its type", second)
	}
	if third.Bits != nil || third.Type != nil || third.Comment != "comment-only" {
		t.Errorf("third key = %+v, want no bits and no type", third)
	}

	if key := data.GPG.Keys[0]; *key.Algorithm != "rsa4096" || key.KeyID != "0A1B2C3D" || key.UserID != "Dev Example <dev@example.test>" {
		t.Errorf("gpg key = %+v", key)
	}
	if key := data.GPG.Keys[1]; key.Algorithm != nil || key.KeyID != "4E5F6A7B" {
		t.Errorf("gpg key without an algorithm = %+v", key)
	}
	if !data.Keyring.Supported || data.Keyring.KeyCount != 3 {
		t.Errorf("keyring = %+v", data.Keyring)
	}
	if !data.SSHAgent.Installed || data.SSHAgent.Status != output.ProbeOK || data.GPG.Status != output.ProbeOK {
		t.Errorf("statuses = %+v, %+v; want installed and ok", data.SSHAgent, data.GPG)
	}
}

// A probe that did not complete must not read as "there are no keys": the
// document says which tools answered.
func TestSecurityDataSaysWhichProbesDidNotComplete(t *testing.T) {
	tools := &fakeSecurityTools{
		outputs: map[string]string{sshAddBinary: sampleSSHAddList},
		hang:    map[string]bool{gpgBinary: true},
	}
	host := fakeSecurityHost(goosDarwin, tools)
	host.timeout = 20 * time.Millisecond

	data := securityData(host.gather(t.Context()))
	mustMatchSchema(t, outputschema.KindStatusSecurity, &data)

	if data.SSHAgent.Status != output.ProbeOK || len(data.SSHAgent.Keys) != 2 {
		t.Errorf("sshAgent = %+v, want ok with the 2 sample keys", data.SSHAgent)
	}
	if !data.GPG.Installed || data.GPG.Status != output.ProbeTimedOut || len(data.GPG.Keys) != 0 {
		t.Errorf("gpg = %+v, want installed, timedOut and no keys", data.GPG)
	}
	if data.Keyring.Supported || data.Keyring.Status != output.ProbeUnsupported {
		t.Errorf("keyring = %+v, want unsupported on macOS", data.Keyring)
	}
}

func TestSecurityDataOfAMachineWithoutTheTools(t *testing.T) {
	host := fakeSecurityHost(goosLinux, &fakeSecurityTools{})
	host.installed = func(string) bool { return false }

	data := securityData(host.gather(t.Context()))
	mustMatchSchema(t, outputschema.KindStatusSecurity, &data)

	if data.SSHAgent.Installed || data.GPG.Installed {
		t.Errorf("installed = %v, %v; want false", data.SSHAgent.Installed, data.GPG.Installed)
	}
	for name, status := range map[string]string{
		"sshAgent": data.SSHAgent.Status, "gpg": data.GPG.Status, "keyring": data.Keyring.Status,
	} {
		if status != output.ProbeNotInstalled {
			t.Errorf("%s status = %q, want %q", name, status, output.ProbeNotInstalled)
		}
	}
	if !data.Keyring.Supported {
		t.Error("keyring.supported = false on Linux")
	}
}

// The structured parsers and the display lines must describe the same keys.
func TestSecurityDisplayLinesComeFromTheStructuredKeys(t *testing.T) {
	sshAdd := "256 SHA256:EXAMPLEexampleEXAMPLEexampleEXAMPLEexample0 dev@dev-laptop (ED25519)\n"
	assertStrings(t, parseSSHAddList(sshAdd), []string{"256 SHA256:EXAMPLEexampl... dev@dev-laptop (ED25519)"})

	gpg := "pub   rsa4096/0A1B2C3D 2024-01-01 [SC]\nuid         [ultimate] Dev Example <dev@example.test>\n"
	assertStrings(t, parseGPGKeyList(gpg), []string{"rsa4096/0A1B2C3D - Dev Example <dev@example.test>"})

	keyctl := "Keyring\n 123 --alswrv 1000 1000  \\_ user: example\n 456 --alswrv 1000 1000  \\_ user: other\n"
	if got := countKeyringKeys(keyctl); got != 2 {
		t.Errorf("countKeyringKeys = %d, want 2", got)
	}
	assertText(t, parseKeyctlShow(keyctl), "2 keys in user keyring")
	if got := countKeyringKeys("Keyring\n"); got != 0 || parseKeyctlShow("Keyring\n") != "" {
		t.Errorf("an empty keyring has %d keys, want 0 and no summary", got)
	}
}

func TestSystemctlData(t *testing.T) {
	available := systemctlData(goosLinux, true, &SystemctlInfo{SystemRunning: 42, SystemFailed: 1, UserRunning: 7})
	mustMatchSchema(t, outputschema.KindStatusSystemctl, &available)
	if !available.Available || available.UnavailableReason != nil || available.System.Failed != 1 || available.User.Running != 7 {
		t.Errorf("available = %+v", available)
	}

	for goos, wantReason := range map[string]string{
		goosDarwin:  output.SystemdUnsupportedOS,
		goosWindows: output.SystemdUnsupportedOS,
		goosLinux:   output.SystemdNotInstalled,
	} {
		data := systemctlData(goos, false, nil)
		mustMatchSchema(t, outputschema.KindStatusSystemctl, &data)
		if data.Available || data.UnavailableReason == nil || *data.UnavailableReason != wantReason {
			t.Errorf("%s without systemctl = %+v, want reason %q", goos, data, wantReason)
		}
		// The document and the text notice must agree on when there is nothing to report.
		if systemctlNotice(goos, false) == "" {
			t.Errorf("%s: the text output has no notice for this case", goos)
		}
	}
}

func TestGitData(t *testing.T) {
	configured := gitData(&GitConfigInfo{UserName: "Dev Example", UserEmail: "dev@example.test"})
	mustMatchSchema(t, outputschema.KindStatusGit, &configured)
	if !configured.Installed || *configured.UserName != "Dev Example" || configured.CoreEditor != nil {
		t.Errorf("configured = %+v, want an unset editor to be null", configured)
	}

	missing := gitData(nil)
	mustMatchSchema(t, outputschema.KindStatusGit, &missing)
	if missing.Installed || missing.UserName != nil {
		t.Errorf("missing = %+v, want installed: false", missing)
	}
}

func TestCloudNativeData(t *testing.T) {
	detected := []CloudCLIInfo{
		{Name: cliAWS, Version: "2.33.1", ProfileCount: 2, Profiles: []string{"default", "sandbox"}, Connected: true, Configured: true},
		{Name: cliGCloud, Profiles: []string{}},
		{
			Name: cliKubectl, Version: "1.31.0", KustomizeVersion: "5.4.2",
			ProfileCount: 1, Profiles: []string{"example-cluster"}, Configured: true,
		},
	}

	data := cloudNativeData(cloudCLINames(), detected)
	document := mustMatchSchema(t, outputschema.KindStatusCloudNative, &data)

	for _, name := range []string{"sandbox", "example-cluster"} {
		if strings.Contains(document, name) {
			t.Errorf("profile name %q reached the JSON output; only the count may:\n%s", name, document)
		}
	}
	if len(data.CLIs) != len(cloudCLIs) {
		t.Fatalf("got %d CLIs, want all %d", len(data.CLIs), len(cloudCLIs))
	}
	aws, gcloud, azure, kubectl := data.CLIs[0], data.CLIs[1], data.CLIs[2], data.CLIs[3]
	if !aws.Installed || !aws.Configured || !aws.Connected || aws.ProfileCount != 2 || *aws.Version != "2.33.1" {
		t.Errorf("aws = %+v", aws)
	}
	if !gcloud.Installed || gcloud.Configured || gcloud.Version != nil {
		t.Errorf("gcloud = %+v, want installed but not configured", gcloud)
	}
	if azure.Name != cliAzure || azure.Installed {
		t.Errorf("az = %+v, want not installed", azure)
	}
	if *kubectl.KustomizeVersion != "5.4.2" || aws.KustomizeVersion != nil {
		t.Errorf("kustomizeVersion: kubectl %v, aws %v", kubectl.KustomizeVersion, aws.KustomizeVersion)
	}

	none := cloudNativeData(cloudCLINames(), nil)
	mustMatchSchema(t, outputschema.KindStatusCloudNative, &none)
}

func TestAWSDataMasksAccountIDs(t *testing.T) {
	// 123456789012 is the account ID AWS uses in its own documentation.
	const accountID = "123456789012"
	reports := []awsProfileReport{
		{
			Profile: "default", IsDefault: true, Connected: true, DefaultRegion: "us-east-1",
			Regions: []awsRegionReport{
				{Region: "us-east-1", IsDefault: true, Counts: map[string]int64{"s3::bucket": 3, "ec2::instance": 2, "sns::topic": 0}},
			},
		},
		{
			Profile: "AdministratorAccess-" + accountID, Connected: true,
			ConfigErr: errors.New("assuming arn:aws:iam::" + accountID + ":role/example failed"),
		},
		{Profile: "expired"},
	}

	data := awsData(true, "2.33.1", reports)
	document := mustMatchSchema(t, outputschema.KindStatusCloudNativeAWS, &data)
	if strings.Contains(document, accountID) {
		t.Fatalf("an AWS account ID reached the JSON output:\n%s", document)
	}

	region := data.Profiles[0].Regions[0]
	wantResources := []output.AWSResource{{Type: "ec2::instance", Count: 2}, {Type: "s3::bucket", Count: 3}}
	if region.ResourceCount != 5 || !slices.Equal(region.Resources, wantResources) {
		t.Errorf("region = %+v, want 5 resources ordered by type, without empty types", region)
	}
	if masked := data.Profiles[1]; masked.Name != "AdministratorAccess-"+redact.Mask || masked.Error == nil {
		t.Errorf("profile = %+v, want the account ID masked and the error kept", masked)
	}
	if expired := data.Profiles[2]; expired.Connected || expired.DefaultRegion != nil || expired.Error != nil {
		t.Errorf("expired = %+v", expired)
	}

	absent := awsData(false, "", nil)
	mustMatchSchema(t, outputschema.KindStatusCloudNativeAWS, &absent)
	if absent.Installed || absent.Version != nil {
		t.Errorf("absent = %+v", absent)
	}
}

func TestBootstrapStatusData(t *testing.T) {
	errMissing := errors.New("\x1b[31mcommand not found\x1b[0m")
	sections := []bootstrapSection{
		{Name: "Directories", Report: "\x1b[32mPRESENT\x1b[0m ~/src\n\n\tPRESENT ~/bin\n"},
		{
			Name:     "Tools",
			Report:   "INSTALLED git\nMISSING tmux\n",
			Failures: []model.StepFailure{{Step: "tmux", Err: errMissing}},
		},
	}

	data := bootstrapStatusData("linux", sections)
	document := mustMatchSchema(t, outputschema.KindBootstrapStatus, &data)
	if strings.Contains(document, "\\u001b") {
		t.Errorf("colour codes reached the JSON output:\n%s", document)
	}

	if data.Configured || !data.Sections[0].Configured || data.Sections[1].Configured {
		t.Errorf("configured flags are wrong: %+v", data)
	}
	if !slices.Equal(data.Sections[0].Report, []string{"PRESENT ~/src", "PRESENT ~/bin"}) {
		t.Errorf("report = %q", data.Sections[0].Report)
	}
	want := []output.BootstrapStep{{Step: "tmux", Reason: "command not found"}}
	if !slices.Equal(data.Sections[1].NotInPlace, want) {
		t.Errorf("notInPlace = %+v, want %+v", data.Sections[1].NotInPlace, want)
	}
	if got := bootstrapFailures(sections); len(got) != 1 || got[0].Step != "tmux" {
		t.Errorf("bootstrapFailures = %+v", got)
	}

	configured := bootstrapStatusData("linux", sections[:1])
	mustMatchSchema(t, outputschema.KindBootstrapStatus, &configured)
	if !configured.Configured {
		t.Error("a machine with nothing missing must be configured")
	}
	none := bootstrapStatusData("linux", nil)
	mustMatchSchema(t, outputschema.KindBootstrapStatus, &none)
}

func TestInspectBootstrapValidatesWithoutInstalling(t *testing.T) {
	var calls []string
	sections := inspectBootstrap(t.Context(), []model.IMachineConfiguration{
		fakeStep{name: "present", calls: &calls},
		fakeStep{name: "missing", validateErr: errFakeCommand, calls: &calls},
	})
	if !slices.Equal(calls, []string{"present.validate", "missing.validate"}) {
		t.Errorf("calls = %v, want every configuration validated and nothing else", calls)
	}
	if len(sections) != 2 || len(sections[0].Failures) != 0 || len(sections[1].Failures) != 1 {
		t.Fatalf("sections = %+v", sections)
	}
	if sections[1].Failures[0].Step != "missing" || sections[1].Report != "checked missing" {
		t.Errorf("sections[1] = %+v", sections[1])
	}
}
