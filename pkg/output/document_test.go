package output_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aallbrig/allbctl/pkg/output"
	"github.com/aallbrig/allbctl/pkg/outputschema"
)

// update rewrites the golden files instead of comparing against them:
//
//	go test ./pkg/output -update
var update = flag.Bool("update", false, "rewrite the golden files in testdata")

func fixedMeta() output.Meta {
	return output.Meta{
		// Not UTC on purpose: the envelope must convert.
		GeneratedAt:    time.Date(2026, time.January, 2, 5, 4, 5, 999, time.FixedZone("UTC+2", 2*60*60)),
		AllbctlVersion: "1.2.3",
		Host:           output.Host{OS: "linux", Arch: "amd64"},
	}
}

func encodeFixture(t *testing.T, fx fixture) []byte {
	t.Helper()

	encoded, err := output.Encode(fx.kind, fixedMeta(), fx.data)
	if err != nil {
		t.Fatalf("Encode(%s/%s): %v", fx.kind, fx.name, err)
	}
	return encoded
}

func TestEveryKindHasAFullAndAnEmptyFixture(t *testing.T) {
	t.Parallel()

	have := map[outputschema.Kind]map[string]bool{}
	for _, fx := range fixtures() {
		if have[fx.kind] == nil {
			have[fx.kind] = map[string]bool{}
		}
		if have[fx.kind][fx.name] {
			t.Errorf("fixture %s/%s is defined twice", fx.kind, fx.name)
		}
		have[fx.kind][fx.name] = true
	}

	for _, kind := range outputschema.Kinds() {
		for _, name := range []string{"full", "empty"} {
			if !have[kind][name] {
				t.Errorf("kind %s has no %q fixture", kind, name)
			}
		}
	}
	if len(have) != len(outputschema.Kinds()) {
		t.Errorf("fixtures exist for %d kinds, but there are %d kinds", len(have), len(outputschema.Kinds()))
	}
}

func TestFixturesMatchTheirSchema(t *testing.T) {
	t.Parallel()

	for _, fx := range fixtures() {
		t.Run(string(fx.kind)+"/"+fx.name, func(t *testing.T) {
			t.Parallel()
			encoded := encodeFixture(t, fx)
			if err := outputschema.Validate(fx.kind, encoded); err != nil {
				t.Errorf("%v\n%s", err, encoded)
			}
		})
	}
}

// TestGolden pins the exact JSON of every fixture, so that a renamed,
// added or removed field shows up in review as a diff of testdata.
func TestGolden(t *testing.T) {
	t.Parallel()

	for _, fx := range fixtures() {
		t.Run(string(fx.kind)+"/"+fx.name, func(t *testing.T) {
			t.Parallel()
			encoded := encodeFixture(t, fx)
			path := filepath.Join("testdata", string(fx.kind)+"."+fx.name+".golden.json")

			if *update {
				if err := os.WriteFile(path, encoded, 0o644); err != nil {
					t.Fatalf("writing %s: %v", path, err)
				}
				return
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("reading the golden file (create it with `go test ./pkg/output -update`): %v", err)
			}
			want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
			if !bytes.Equal(encoded, want) {
				t.Errorf("%s differs from the encoded fixture.\n"+
					"If the change is intended, update the schema and docs too and run `go test ./pkg/output -update`.\n"+
					"got:\n%s\nwant:\n%s", path, encoded, want)
			}
		})
	}
}

func TestGoldenFilesAllBelongToAFixture(t *testing.T) {
	t.Parallel()

	want := map[string]bool{}
	for _, fx := range fixtures() {
		want[string(fx.kind)+"."+fx.name+".golden.json"] = true
	}

	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatalf("reading testdata: %v", err)
	}
	for _, entry := range entries {
		if !want[entry.Name()] {
			t.Errorf("testdata/%s belongs to no fixture; delete it", entry.Name())
		}
	}
}

func TestEncodeEnvelope(t *testing.T) {
	t.Parallel()

	encoded, err := output.Encode(outputschema.KindVersion, fixedMeta(), &output.VersionData{Version: "1.2.3", Commit: "abc1234"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	if !bytes.HasSuffix(encoded, []byte("}\n")) || bytes.Count(encoded, []byte("\n}\n")) != 1 {
		t.Errorf("output must be one document followed by a newline:\n%q", encoded)
	}

	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}
	if decoder.More() {
		t.Error("output holds more than one JSON document")
	}

	want := map[string]any{
		"apiVersion":     "allbctl/v1",
		"kind":           "Version",
		"generatedAt":    "2026-01-02T03:04:05Z",
		"allbctlVersion": "1.2.3",
		"host":           map[string]any{"os": "linux", "arch": "amd64"},
		"data":           map[string]any{"version": "1.2.3", "commit": "abc1234"},
	}
	if !reflect.DeepEqual(document, want) {
		t.Errorf("document = %v\nwant       %v", document, want)
	}
}

func TestEncodeDoesNotEscapeHTML(t *testing.T) {
	t.Parallel()

	data := &output.GitData{Installed: true, UserName: new("Dev <dev@example.test> & co")}
	encoded, err := output.Encode(outputschema.KindStatusGit, fixedMeta(), data)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(encoded), `"Dev <dev@example.test> & co"`) {
		t.Errorf("<, > and & must not be escaped:\n%s", encoded)
	}
}

func TestEncodeRejectsWhatItCannotNormalize(t *testing.T) {
	t.Parallel()

	var missing *output.VersionData
	for name, data := range map[string]any{
		"a value":       output.VersionData{},
		"a nil pointer": missing,
		"nil":           nil,
	} {
		if _, err := output.Encode(outputschema.KindVersion, fixedMeta(), data); err == nil {
			t.Errorf("Encode accepted %s as data", name)
		}
	}
}

// TestArraysAreNeverNull encodes the zero value of every data type: each
// array must come out as [] even though nothing set it.
func TestArraysAreNeverNull(t *testing.T) {
	t.Parallel()

	seen := map[reflect.Type]bool{}
	for _, fx := range fixtures() {
		dataType := reflect.TypeOf(fx.data).Elem()
		if seen[dataType] {
			continue
		}
		seen[dataType] = true

		zero := reflect.New(dataType)
		// One element in every top-level slice, so nested slices are reached too.
		growSlices(zero.Elem())

		encoded, err := output.Encode(fx.kind, fixedMeta(), zero.Interface())
		if err != nil {
			t.Fatalf("Encode(zero %s): %v", dataType, err)
		}

		var document struct {
			Data any `json:"data"`
		}
		if err := json.Unmarshal(encoded, &document); err != nil {
			t.Fatal(err)
		}
		assertNoNullArrays(t, dataType, zero.Elem(), document.Data)
	}
}

// growSlices appends one zero element to every slice of structs reachable
// from value, recursively.
func growSlices(value reflect.Value) {
	switch value.Kind() {
	case reflect.Struct:
		for _, field := range value.Fields() {
			growSlices(field)
		}
	case reflect.Slice:
		if value.Type().Elem().Kind() != reflect.Struct {
			return
		}
		value.Set(reflect.Append(value, reflect.Zero(value.Type().Elem())))
		growSlices(value.Index(0))
	default:
	}
}

// assertNoNullArrays walks the Go value and its decoded JSON together and
// fails for every slice field that was rendered as null.
func assertNoNullArrays(t *testing.T, dataType reflect.Type, value reflect.Value, decoded any) {
	t.Helper()

	switch value.Kind() {
	case reflect.Struct:
		object, ok := decoded.(map[string]any)
		if !ok {
			t.Errorf("%s: a struct was not rendered as an object", dataType)
			return
		}
		for i := range value.NumField() {
			field := value.Type().Field(i)
			if field.Anonymous {
				assertNoNullArrays(t, dataType, value.Field(i), decoded)
				continue
			}
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "" {
				t.Errorf("%s: field %s has no json name", dataType, field.Name)
				continue
			}
			child, present := object[name]
			if !present {
				t.Errorf("%s: field %s (%q) is missing from the output", dataType, field.Name, name)
				continue
			}
			assertNoNullArrays(t, dataType, value.Field(i), child)
		}
	case reflect.Slice:
		items, ok := decoded.([]any)
		if !ok {
			t.Errorf("%s: a slice was rendered as %v, want an array", dataType, decoded)
			return
		}
		for i := range min(value.Len(), len(items)) {
			assertNoNullArrays(t, dataType, value.Index(i), items[i])
		}
	default:
	}
}

// TestJSONNamesAreLowerCamelCase keeps the key style uniform.
func TestJSONNamesAreLowerCamelCase(t *testing.T) {
	t.Parallel()

	seen := map[reflect.Type]bool{}
	var check func(typ reflect.Type)
	check = func(typ reflect.Type) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] {
			return
		}
		seen[typ] = true
		for field := range typ.Fields() {
			check(field.Type)
			if field.Anonymous {
				continue
			}
			tag := field.Tag.Get("json")
			if tag == "" || strings.ContainsAny(tag, ",_-") || tag[:1] != strings.ToLower(tag[:1]) {
				t.Errorf("%s.%s: json tag %q must be a plain lowerCamelCase name (no omitempty: absent values are null)",
					typ.Name(), field.Name, tag)
			}
		}
	}
	for _, fx := range fixtures() {
		check(reflect.TypeOf(fx.data))
	}
}
