// Package output defines allbctl's machine-readable output: the envelope
// every `--output json` document shares and one data type per document kind.
//
// These types are a public contract, described field by field by the JSON
// Schemas under schemas/output. They are designed for consumers rather than
// mirroring the structs the commands gather into: lowerCamelCase keys,
// numbers as numbers, an explicit null (or installed: false) for what is
// absent, and never a null array. Changing a field here means changing its
// schema, the golden files in testdata and the docs in the same commit;
// the schemas forbid unknown properties, so the tests fail otherwise.
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/aallbrig/allbctl/pkg/outputschema"
)

// Document is the envelope around every command's data.
type Document struct {
	APIVersion     string `json:"apiVersion"`
	Kind           string `json:"kind"`
	GeneratedAt    string `json:"generatedAt"`
	AllbctlVersion string `json:"allbctlVersion"`
	Host           Host   `json:"host"`
	Data           any    `json:"data"`
}

// Host identifies the platform a document describes.
type Host struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// Meta is what the envelope says about the run that produced a document.
type Meta struct {
	// GeneratedAt is when the data was gathered; it is rendered in UTC.
	GeneratedAt time.Time
	// AllbctlVersion is the version of the running binary.
	AllbctlVersion string
	Host           Host
}

// Update is a newer release of an installed tool.
type Update struct {
	Version string `json:"version"`
	LTS     bool   `json:"lts"`
}

// Tool is a program allbctl looks for: installed or not, and at which
// version.
type Tool struct {
	Name      string  `json:"name"`
	Installed bool    `json:"installed"`
	Version   *string `json:"version"`
	Update    *Update `json:"update"`
}

// Encode renders the document of the given kind as indented JSON followed
// by a newline. data must be a pointer to the kind's data type; its nil
// slices are replaced by empty ones first, so that an array is never null.
func Encode(kind outputschema.Kind, meta Meta, data any) ([]byte, error) {
	value := reflect.ValueOf(data)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return nil, fmt.Errorf("encoding %s: data must be a non-nil pointer, got %T", kind, data)
	}
	fillNilSlices(value)

	document := Document{
		APIVersion:     outputschema.APIVersion,
		Kind:           string(kind),
		GeneratedAt:    meta.GeneratedAt.UTC().Format(time.RFC3339),
		AllbctlVersion: meta.AllbctlVersion,
		Host:           meta.Host,
		Data:           data,
	}

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	// Output is read by programs, not embedded in HTML: keep <, > and & as they are.
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		return nil, fmt.Errorf("encoding %s: %w", kind, err)
	}
	return out.Bytes(), nil
}

// fillNilSlices replaces every nil slice reachable from value with an empty
// one. encoding/json renders a nil slice as null, which the contract forbids.
func fillNilSlices(value reflect.Value) {
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !value.IsNil() {
			fillNilSlices(value.Elem())
		}
	case reflect.Struct:
		for _, field := range value.Fields() {
			if field.CanSet() {
				fillNilSlices(field)
			}
		}
	case reflect.Slice:
		if value.IsNil() {
			value.Set(reflect.MakeSlice(value.Type(), 0, 0))
			return
		}
		for i := range value.Len() {
			fillNilSlices(value.Index(i))
		}
	default:
		// Scalars have nothing to fill. Maps are not used by the data types:
		// their key order would make the output depend on the encoder.
	}
}

// String returns a pointer to s, or nil when s is empty or one of the
// placeholders the text output uses for "unknown".
func String(s string, unknown ...string) *string {
	if s == "" {
		return nil
	}
	if slices.Contains(unknown, s) {
		return nil
	}
	return &s
}
