//go:build acceptance

package acceptance

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// jsonCommand is a command that has a machine-readable output, and the kind
// of document it prints.
type jsonCommand struct {
	kind string
	args []string
	// offlineOnly marks a command that must never run with real tools on
	// PATH: `status cloud-native aws` would query real cloud accounts.
	offlineOnly bool
	// mayExitOne marks `bootstrap status`, which reports a machine that is
	// not fully configured through exit code 1, after printing its document.
	mayExitOne bool
}

func jsonCommands() []jsonCommand {
	return []jsonCommand{
		{kind: "Status", args: []string{"status"}},
		{kind: "StatusRuntimes", args: []string{"status", "runtimes"}},
		{kind: "StatusPackages", args: []string{"status", "list-packages"}},
		{kind: "StatusProjects", args: []string{"status", "projects"}},
		{kind: "StatusProjects", args: []string{"status", "projects", "--dirty"}},
		{kind: "StatusDatabases", args: []string{"status", "db"}},
		{kind: "StatusDatabases", args: []string{"status", "db", "--detail"}},
		{kind: "StatusNetwork", args: []string{"status", "network"}},
		{kind: "StatusContainers", args: []string{"status", "containers"}},
		{kind: "StatusSecurity", args: []string{"status", "security"}},
		{kind: "StatusSystemctl", args: []string{"status", "systemctl"}},
		{kind: "StatusGit", args: []string{"status", "git"}},
		{kind: "StatusPorts", args: []string{"status", "ports"}},
		{kind: "StatusCloudNative", args: []string{"status", "cloud-native"}},
		{kind: "StatusCloudNativeAws", args: []string{"status", "cloud-native", "aws"}, offlineOnly: true},
		{kind: "Version", args: []string{"version"}},
		{kind: "BootstrapStatus", args: []string{"bootstrap", "status"}, mayExitOne: true},
	}
}

// secretEnv puts the sentinel secret into every credential variable the
// redaction test uses. No JSON document may ever contain it.
func secretEnv() []string {
	return []string{
		"PGPASSWORD=" + sentinelSecret,
		"MYSQL_PWD=" + sentinelSecret,
		"REDIS_PASSWORD=" + sentinelSecret,
		"MONGO_INITDB_ROOT_PASSWORD=" + sentinelSecret,
		"POSTGRES_URL=postgres://app:" + sentinelSecret + "@db.example.test/app",
		"PGHOST=db.example.test",
	}
}

// schemaSet holds the schemas as the binary under test prints them.
type schemaSet struct {
	kinds  []string
	byKind map[string]*jsonschema.Schema
	bundle *jsonschema.Schema
}

// printedSchema runs `allbctl schema <args>` and decodes what it prints.
func printedSchema(t *testing.T, args ...string) (id string, doc any) {
	t.Helper()

	res := run(t, nil, append([]string{"schema"}, args...)...)
	if res.exitCode != 0 || res.stderr != "" {
		t.Fatalf("`allbctl schema %s`: exit code %d\nstderr:\n%s", strings.Join(args, " "), res.exitCode, res.stderr)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(res.stdout))
	if err != nil {
		t.Fatalf("`allbctl schema %s` did not print JSON: %v", strings.Join(args, " "), err)
	}
	var header struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &header); err != nil || header.ID == "" {
		t.Fatalf("`allbctl schema %s` printed a schema without $id (%v)", strings.Join(args, " "), err)
	}
	return header.ID, doc
}

// schemas asks the binary for every schema, the way a consumer without
// network access would: one `allbctl schema <kind>` per kind plus the shared
// envelope, and separately the --all bundle.
func schemas(t *testing.T) *schemaSet {
	t.Helper()

	list := run(t, nil, "schema")
	if list.exitCode != 0 {
		t.Fatalf("`allbctl schema`: exit code %d\nstderr:\n%s", list.exitCode, list.stderr)
	}
	set := &schemaSet{
		kinds:  strings.Fields(list.stdout),
		byKind: map[string]*jsonschema.Schema{},
	}

	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	ids := map[string]string{}
	for _, name := range append([]string{"envelope"}, set.kinds...) {
		id, doc := printedSchema(t, name)
		if err := compiler.AddResource(id, doc); err != nil {
			t.Fatalf("schema %s: %v", name, err)
		}
		ids[name] = id
	}
	for _, kind := range set.kinds {
		compiled, err := compiler.Compile(ids[kind])
		if err != nil {
			t.Fatalf("the schema of %s does not compile from what `allbctl schema` prints: %v", kind, err)
		}
		set.byKind[kind] = compiled
	}

	bundleID, bundle := printedSchema(t, "--all")
	bundleCompiler := jsonschema.NewCompiler()
	bundleCompiler.AssertFormat()
	if err := bundleCompiler.AddResource(bundleID, bundle); err != nil {
		t.Fatalf("bundle: %v", err)
	}
	compiled, err := bundleCompiler.Compile(bundleID)
	if err != nil {
		t.Fatalf("the --all bundle does not compile on its own: %v", err)
	}
	set.bundle = compiled
	return set
}

// assertDocument checks the contract of --output json: stdout is exactly
// one JSON document followed by a newline, of the expected kind, valid
// against the schema the same binary prints, and free of secrets.
func assertDocument(t *testing.T, set *schemaSet, command jsonCommand, res result) {
	t.Helper()

	if strings.Contains(res.combined(), sentinelSecret) {
		t.Fatal("a credential from the environment reached the output")
	}
	if strings.Contains(res.combined(), "panic:") {
		t.Fatalf("command panicked:\n%s", res.combined())
	}
	if !strings.HasSuffix(res.stdout, "}\n") {
		t.Fatalf("stdout must be one JSON document followed by a newline, got:\n%s", res.stdout)
	}

	decoder := json.NewDecoder(strings.NewReader(res.stdout))
	var envelope struct {
		APIVersion  string `json:"apiVersion"`
		Kind        string `json:"kind"`
		GeneratedAt string `json:"generatedAt"`
		Host        struct {
			OS   string `json:"os"`
			Arch string `json:"arch"`
		} `json:"host"`
	}
	if err := decoder.Decode(&envelope); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, res.stdout)
	}
	if decoder.More() {
		t.Errorf("stdout holds something after the document:\n%s", res.stdout)
	}

	if envelope.APIVersion != "allbctl/v1" || envelope.Kind != command.kind {
		t.Errorf("apiVersion %q, kind %q; want allbctl/v1 and %s", envelope.APIVersion, envelope.Kind, command.kind)
	}
	if envelope.Host.OS != runtime.GOOS || envelope.Host.Arch != runtime.GOARCH {
		t.Errorf("host = %+v, want %s/%s", envelope.Host, runtime.GOOS, runtime.GOARCH)
	}
	generated, err := time.Parse(time.RFC3339, envelope.GeneratedAt)
	if err != nil || !strings.HasSuffix(envelope.GeneratedAt, "Z") || time.Since(generated).Abs() > time.Hour {
		t.Errorf("generatedAt = %q, want the current time in UTC (%v)", envelope.GeneratedAt, err)
	}

	document, err := jsonschema.UnmarshalJSON(strings.NewReader(res.stdout))
	if err != nil {
		t.Fatal(err)
	}
	schema, ok := set.byKind[command.kind]
	if !ok {
		t.Fatalf("`allbctl schema` does not list the kind %s", command.kind)
	}
	if err := schema.Validate(document); err != nil {
		t.Errorf("the document does not match `allbctl schema %s`: %v\n%s", command.kind, err, res.stdout)
	}
	if err := set.bundle.Validate(document); err != nil {
		t.Errorf("the document does not match the `allbctl schema --all` bundle: %v", err)
	}
}

func assertJSONExit(t *testing.T, command jsonCommand, res result) {
	t.Helper()

	switch {
	case res.exitCode == 0:
		if res.stderr != "" {
			t.Errorf("a successful command wrote to stderr:\n%s", res.stderr)
		}
	case res.exitCode == exitFailure && command.mayExitOne:
		// The document was printed; the failure is explained on stderr.
		if res.stderr == "" {
			t.Error("exit code 1 without an explanation on stderr")
		}
	default:
		t.Fatalf("exit code = %d\nstderr:\n%s", res.exitCode, res.stderr)
	}
}

// TestJSONOutputOnThisHost runs every command with --output json against
// the tools this machine really has.
func TestJSONOutputOnThisHost(t *testing.T) {
	t.Parallel()
	set := schemas(t)

	for _, command := range jsonCommands() {
		if command.offlineOnly {
			continue
		}
		t.Run(strings.Join(command.args, " "), func(t *testing.T) {
			t.Parallel()
			res := run(t, secretEnv(), append(command.args, "--output", "json")...)
			assertJSONExit(t, command, res)
			assertDocument(t, set, command, res)
		})
	}
}

// TestJSONOutputWithoutAnyTool is the empty-host case: with nothing on
// PATH every command must still print a complete, valid document, in which
// absent tools are explicit rather than missing.
func TestJSONOutputWithoutAnyTool(t *testing.T) {
	t.Parallel()
	set := schemas(t)

	for _, command := range jsonCommands() {
		t.Run(strings.Join(command.args, " "), func(t *testing.T) {
			t.Parallel()
			env := append(withoutTools(t), secretEnv()...)
			res := run(t, env, append(command.args, "-o", "json")...)
			assertJSONExit(t, command, res)
			assertDocument(t, set, command, res)
		})
	}
}

// TestEveryKindIsProducedByACommand keeps this suite complete: a kind that
// `allbctl schema` lists must be exercised above.
func TestEveryKindIsProducedByACommand(t *testing.T) {
	t.Parallel()

	covered := map[string]bool{}
	for _, command := range jsonCommands() {
		covered[command.kind] = true
	}
	set := schemas(t)
	for _, kind := range set.kinds {
		if !covered[kind] {
			t.Errorf("no acceptance test runs a command of kind %s", kind)
		}
	}
	if len(covered) != len(set.kinds) {
		t.Errorf("the tests cover %d kinds, `allbctl schema` lists %d", len(covered), len(set.kinds))
	}
}

// Absent tools are reported, not omitted.
func TestJSONReportsAbsentToolsExplicitly(t *testing.T) {
	t.Parallel()

	res := run(t, withoutTools(t), "status", "git", "--output=json")
	var document struct {
		Data struct {
			Installed *bool   `json:"installed"`
			UserName  *string `json:"userName"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &document); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, res.stdout)
	}
	if document.Data.Installed == nil || *document.Data.Installed || document.Data.UserName != nil {
		t.Errorf("want installed: false and userName: null, got:\n%s", res.stdout)
	}
	if !bytes.Contains([]byte(res.stdout), []byte(`"userName": null`)) {
		t.Errorf("an unknown value must be an explicit null:\n%s", res.stdout)
	}
}

func TestDatabaseEnvironmentIsRedactedInJSON(t *testing.T) {
	t.Parallel()

	res := run(t, secretEnv(), "status", "db", "--detail", "--output", "json")
	if res.exitCode != 0 {
		t.Fatalf("exit code = %d\nstderr:\n%s", res.exitCode, res.stderr)
	}
	if strings.Contains(res.combined(), sentinelSecret) {
		t.Fatal("`status db --detail --output json` printed a database password in clear text")
	}
}

// TestTextIsStillTheDefault: --output text and no flag print the same thing,
// and it is not JSON.
func TestTextIsStillTheDefault(t *testing.T) {
	t.Parallel()

	plain := run(t, withoutTools(t), "status", "git")
	explicit := run(t, withoutTools(t), "status", "git", "--output", "text")
	if plain.stdout != explicit.stdout || plain.exitCode != 0 || explicit.exitCode != 0 {
		t.Errorf("--output text differs from the default:\n%q\n%q", plain.stdout, explicit.stdout)
	}
	if strings.HasPrefix(plain.stdout, "{") {
		t.Errorf("the default output is JSON:\n%s", plain.stdout)
	}
}

func TestInvalidOutputFormatIsAUsageError(t *testing.T) {
	t.Parallel()

	cases := [][]string{
		{"status", "--output", "yaml"},
		{"status", "ports", "-o", "xml"},
		{"status", "cloud-native", "aws", "--output=JSON"},
		{"version", "--output", "yaml"},
		{"bootstrap", "status", "-o", "yaml"},
		// Commands that change the machine, or print no report, have no --output.
		{"update", "--dry-run", "--output", "json"},
		{"schema", "--output", "json"},
		// Detail views that are not implemented have no document to print.
		{"status", "cloud-native", "gcp", "--output", "json"},
		{"status", "cloud-native", "azure", "--output", "json"},
		{"status", "cloud-native", "kubernetes", "--output", "json"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			res := run(t, withoutTools(t), args...)
			if res.exitCode != exitUsage {
				t.Errorf("exit code = %d, want %d (usage error)\nstderr:\n%s", res.exitCode, exitUsage, res.stderr)
			}
			if res.stdout != "" {
				t.Errorf("a usage error printed to stdout:\n%s", res.stdout)
			}
			if !strings.Contains(res.stderr, "Usage:") {
				t.Errorf("stderr should show the usage:\n%s", res.stderr)
			}
		})
	}
}

func TestSchemaCommand(t *testing.T) {
	t.Parallel()

	list := run(t, nil, "schema")
	kinds := strings.Fields(list.stdout)
	if list.exitCode != 0 || len(kinds) < 15 || kinds[0] != "Status" {
		t.Fatalf("`allbctl schema` should list the kinds, one per line:\n%s", list.combined())
	}

	lower := run(t, nil, "schema", "statusports")
	exact := run(t, nil, "schema", "StatusPorts")
	if exact.exitCode != 0 || exact.stdout != lower.stdout || !strings.Contains(exact.stdout, `"title": "StatusPorts"`) {
		t.Errorf("`schema StatusPorts` and `schema statusports` should print the same schema:\n%.300s", exact.combined())
	}

	for _, args := range [][]string{{"schema", "Nope"}, {"schema", "Status", "--all"}, {"schema", "Status", "Version"}} {
		res := run(t, nil, args...)
		if res.exitCode != exitUsage || res.stdout != "" || !strings.Contains(res.stderr, "Usage:") {
			t.Errorf("`allbctl %s`: exit code %d, want a usage error\n%s", strings.Join(args, " "), res.exitCode, res.combined())
		}
	}
}
