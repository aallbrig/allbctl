package outputschema_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/aallbrig/allbctl/pkg/outputschema"
)

const versionDocument = `{
  "apiVersion": "allbctl/v1",
  "kind": "Version",
  "generatedAt": "2026-01-02T03:04:05Z",
  "allbctlVersion": "1.2.3",
  "host": {"os": "linux", "arch": "amd64"},
  "data": {"version": "1.2.3", "commit": "abc1234"}
}`

func TestEveryKindHasASchemaAndEverySchemaHasAKind(t *testing.T) {
	t.Parallel()

	files, err := outputschema.Files()
	if err != nil {
		t.Fatalf("Files: %v", err)
	}

	want := make([]string, 0, len(outputschema.Kinds())+1)
	want = append(want, outputschema.EnvelopeFile)
	for _, kind := range outputschema.Kinds() {
		want = append(want, kind.FileName())
		if _, schemaErr := outputschema.Schema(kind); schemaErr != nil {
			t.Errorf("kind %s has no schema: %v", kind, schemaErr)
		}
	}
	slices.Sort(want)

	if !slices.Equal(files, want) {
		t.Errorf("embedded schema files and kinds disagree:\n  files: %v\n  kinds: %v", files, want)
	}
}

func TestKindsAreUnique(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	for _, kind := range outputschema.Kinds() {
		lower := strings.ToLower(string(kind))
		if seen[lower] {
			t.Errorf("kind %s is listed twice (ignoring case)", kind)
		}
		seen[lower] = true
	}
}

// Compiling a schema validates it against its metaschema, so this is the
// check that every schema is itself valid draft 2020-12.
func TestEverySchemaIsValidDraft2020(t *testing.T) {
	t.Parallel()

	files, err := outputschema.Files()
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	compiler, err := outputschema.Compiler()
	if err != nil {
		t.Fatalf("Compiler: %v", err)
	}

	for _, name := range files {
		schema, err := compiler.Compile(outputschema.BaseURL + name)
		if err != nil {
			t.Errorf("%s is not a valid schema: %v", name, err)
			continue
		}
		if schema.DraftVersion != 2020 {
			t.Errorf("%s: draft version = %d, want 2020-12", name, schema.DraftVersion)
		}
	}
}

func TestSchemaHeaders(t *testing.T) {
	t.Parallel()

	for _, kind := range outputschema.Kinds() {
		schema := decodeSchema(t, kind.FileName())

		for key, want := range map[string]string{
			"$schema": "https://json-schema.org/draft/2020-12/schema",
			"$id":     kind.ID(),
			"title":   string(kind),
		} {
			if got := text(schema, key); got != want {
				t.Errorf("%s: %s = %q, want %q", kind, key, got, want)
			}
		}
		if text(schema, "description") == "" {
			t.Errorf("%s: the schema has no description", kind)
		}

		if got := text(object(object(schema, "properties"), "kind"), "const"); got != string(kind) {
			t.Errorf("%s: properties.kind.const = %q, want the kind", kind, got)
		}
	}
}

// TestSchemasAreStrict enforces the house rules that make drift between the
// code and a schema fail the tests: every object lists its properties,
// requires all of them and forbids any other, and every property is
// described.
func TestSchemasAreStrict(t *testing.T) {
	t.Parallel()

	files, err := outputschema.Files()
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	for _, name := range files {
		checkStrict(t, name, decodeSchema(t, name))
	}
}

func checkStrict(t *testing.T, path string, node any) {
	t.Helper()

	switch value := node.(type) {
	case []any:
		for _, item := range value {
			checkStrict(t, path, item)
		}
	case map[string]any:
		if properties, ok := value["properties"].(map[string]any); ok {
			checkObject(t, path, value, properties)
		}
		for key, child := range value {
			checkStrict(t, path+"/"+key, child)
		}
	}
}

func checkObject(t *testing.T, path string, node, properties map[string]any) {
	t.Helper()

	if additional, ok := node["additionalProperties"].(bool); !ok || additional {
		t.Errorf("%s: additionalProperties must be false", path)
	}

	required := stringList(node, "required")
	for name := range properties {
		if !slices.Contains(required, name) {
			t.Errorf("%s: property %q is not required; absent values are null, never omitted", path, name)
		}
		if text(object(properties, name), "description") == "" {
			t.Errorf("%s: property %q has no description", path, name)
		}
	}
	for _, name := range required {
		if _, ok := properties[name]; !ok {
			t.Errorf("%s: %q is required but not a property", path, name)
		}
	}
}

// text returns node[key] when it is a string, and "" otherwise.
func text(node map[string]any, key string) string {
	if value, ok := node[key].(string); ok {
		return value
	}
	return ""
}

// object returns node[key] when it is an object, and nil otherwise.
func object(node map[string]any, key string) map[string]any {
	if value, ok := node[key].(map[string]any); ok {
		return value
	}
	return nil
}

// stringList returns the strings of the array node[key].
func stringList(node map[string]any, key string) []string {
	items, ok := node[key].([]any)
	if !ok {
		return nil
	}
	list := make([]string, 0, len(items))
	for _, item := range items {
		if value, ok := item.(string); ok {
			list = append(list, value)
		}
	}
	return list
}

func decodeSchema(t *testing.T, name string) map[string]any {
	t.Helper()

	content, err := outputschema.File(name)
	if err != nil {
		t.Fatalf("File(%s): %v", name, err)
	}
	var schema map[string]any
	if err := json.Unmarshal(content, &schema); err != nil {
		t.Fatalf("%s is not JSON: %v", name, err)
	}
	return schema
}

func TestValidate(t *testing.T) {
	t.Parallel()

	if err := outputschema.Validate(outputschema.KindVersion, []byte(versionDocument)); err != nil {
		t.Errorf("a valid document was rejected: %v", err)
	}

	invalid := map[string]string{
		"an unknown field":      strings.Replace(versionDocument, `"commit"`, `"extra": 1, "commit"`, 1),
		"a missing field":       strings.Replace(versionDocument, `, "commit": "abc1234"`, ``, 1),
		"another kind":          strings.Replace(versionDocument, `"kind": "Version"`, `"kind": "Status"`, 1),
		"another apiVersion":    strings.Replace(versionDocument, `allbctl/v1`, `allbctl/v2`, 1),
		"a local timestamp":     strings.Replace(versionDocument, `03:04:05Z`, `03:04:05+02:00`, 1),
		"an impossible date":    strings.Replace(versionDocument, `2026-01-02`, `2026-13-02`, 1),
		"an unknown host field": strings.Replace(versionDocument, `"arch": "amd64"`, `"arch": "amd64", "name": "x"`, 1),
		"not JSON":              `{`,
	}
	for name, document := range invalid {
		if err := outputschema.Validate(outputschema.KindVersion, []byte(document)); err == nil {
			t.Errorf("a document with %s was accepted", name)
		}
	}

	err := outputschema.Validate(outputschema.Kind("Nope"), []byte(versionDocument))
	if !errors.Is(err, outputschema.ErrUnknownKind) {
		t.Errorf("Validate(unknown kind) = %v, want ErrUnknownKind", err)
	}
}

func TestLookupIgnoresCase(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"StatusPorts", "statusports", "STATUSPORTS"} {
		kind, err := outputschema.Lookup(name)
		if err != nil || kind != outputschema.KindStatusPorts {
			t.Errorf("Lookup(%q) = %q, %v; want StatusPorts", name, kind, err)
		}
	}
	if _, err := outputschema.Lookup("status-ports"); !errors.Is(err, outputschema.ErrUnknownKind) {
		t.Errorf("Lookup of an unknown name = %v, want ErrUnknownKind", err)
	}
	if _, err := outputschema.Schema(outputschema.Kind("envelope")); !errors.Is(err, outputschema.ErrUnknownKind) {
		t.Errorf("Schema(envelope) = %v, want ErrUnknownKind: the envelope is not a kind", err)
	}
}

// TestBundleValidatesWithoutAnyOtherFile compiles the bundle on its own, as
// a consumer who downloaded only that file would.
func TestBundleValidatesWithoutAnyOtherFile(t *testing.T) {
	t.Parallel()

	bundle, err := outputschema.Bundle()
	if err != nil {
		t.Fatalf("Bundle: %v", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(bundle))
	if err != nil {
		t.Fatalf("the bundle is not JSON: %v", err)
	}

	const url = outputschema.BaseURL + outputschema.BundleFile
	compiler := jsonschema.NewCompiler()
	if addErr := compiler.AddResource(url, doc); addErr != nil {
		t.Fatalf("AddResource: %v", addErr)
	}
	schema, err := compiler.Compile(url)
	if err != nil {
		t.Fatalf("the bundle does not compile on its own: %v", err)
	}

	valid, err := jsonschema.UnmarshalJSON(strings.NewReader(versionDocument))
	if err != nil {
		t.Fatal(err)
	}
	if invalid := schema.Validate(valid); invalid != nil {
		t.Errorf("the bundle rejected a valid Version document: %v", invalid)
	}

	wrongKind, err := jsonschema.UnmarshalJSON(strings.NewReader(strings.Replace(versionDocument, `"Version"`, `"Nope"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if schema.Validate(wrongKind) == nil {
		t.Error("the bundle accepted a document of an unknown kind")
	}
}

// TestPublishedSchemasAreInSync fails when the copies served by the docs
// site are stale; `task gen-schemas` refreshes them.
func TestPublishedSchemasAreInSync(t *testing.T) {
	t.Parallel()

	published := filepath.Join("..", "..", "hugo", "site", "static", "schemas", "v1")

	files, err := outputschema.Files()
	if err != nil {
		t.Fatalf("Files: %v", err)
	}
	want := map[string][]byte{}
	for _, name := range files {
		content, fileErr := outputschema.File(name)
		if fileErr != nil {
			t.Fatal(fileErr)
		}
		want[name] = content
	}
	bundle, err := outputschema.Bundle()
	if err != nil {
		t.Fatalf("Bundle: %v", err)
	}
	want[outputschema.BundleFile] = bundle

	for name, content := range want {
		got, readErr := os.ReadFile(filepath.Join(published, name))
		if readErr != nil {
			t.Errorf("%s is not published (run `task gen-schemas`): %v", name, readErr)
			continue
		}
		if !bytes.Equal(normalizeNewlines(got), normalizeNewlines(content)) {
			t.Errorf("the published %s is stale (run `task gen-schemas`)", name)
		}
	}

	entries, err := os.ReadDir(published)
	if err != nil {
		t.Fatalf("reading the published schemas: %v", err)
	}
	for _, entry := range entries {
		if _, ok := want[entry.Name()]; !ok {
			t.Errorf("%s is published but is not an embedded schema (run `task gen-schemas`)", entry.Name())
		}
	}
}

// normalizeNewlines makes the comparison independent of git's autocrlf.
func normalizeNewlines(content []byte) []byte {
	return bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
}
