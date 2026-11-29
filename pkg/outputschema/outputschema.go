// Package outputschema is the registry of the JSON Schemas that describe
// allbctl's machine-readable output (`--output json`): one schema per
// document kind, plus the envelope definitions they share. The schemas are
// the hand-written files under schemas/output, embedded in the binary.
package outputschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	schemafiles "github.com/aallbrig/allbctl/schemas/output"
)

// APIVersion is the version of the output contract carried by every
// document. Changes within one APIVersion are additive.
const APIVersion = "allbctl/v1"

// BaseURL is where the schemas are published; every schema's $id is BaseURL
// followed by its file name.
const BaseURL = "https://aallbrig.github.io/allbctl/schemas/v1/"

// Kind names a document: the command that produced it and the shape of its
// data.
type Kind string

// The kinds of document allbctl emits, one per command.
const (
	KindStatus               Kind = "Status"
	KindStatusRuntimes       Kind = "StatusRuntimes"
	KindStatusPackages       Kind = "StatusPackages"
	KindStatusProjects       Kind = "StatusProjects"
	KindStatusDatabases      Kind = "StatusDatabases"
	KindStatusNetwork        Kind = "StatusNetwork"
	KindStatusContainers     Kind = "StatusContainers"
	KindStatusSecurity       Kind = "StatusSecurity"
	KindStatusSystemctl      Kind = "StatusSystemctl"
	KindStatusGit            Kind = "StatusGit"
	KindStatusPorts          Kind = "StatusPorts"
	KindStatusCloudNative    Kind = "StatusCloudNative"
	KindStatusCloudNativeAWS Kind = "StatusCloudNativeAws"
	KindVersion              Kind = "Version"
	KindBootstrapStatus      Kind = "BootstrapStatus"
)

// EnvelopeFile is the schema file holding the shared definitions.
const EnvelopeFile = "envelope.schema.json"

// BundleFile is the name the bundle of every schema is published under.
const BundleFile = "bundle.schema.json"

const (
	schemaSuffix  = ".schema.json"
	draft2020URL  = "https://json-schema.org/draft/2020-12/schema"
	bundleComment = "Every allbctl/v1 output schema in one document. " +
		"A document is valid when it matches the schema of its kind."
)

// ErrUnknownKind is returned (wrapped) when a kind has no schema.
var ErrUnknownKind = errors.New("unknown kind")

var kinds = []Kind{
	KindStatus,
	KindStatusRuntimes,
	KindStatusPackages,
	KindStatusProjects,
	KindStatusDatabases,
	KindStatusNetwork,
	KindStatusContainers,
	KindStatusSecurity,
	KindStatusSystemctl,
	KindStatusGit,
	KindStatusPorts,
	KindStatusCloudNative,
	KindStatusCloudNativeAWS,
	KindVersion,
	KindBootstrapStatus,
}

// Kinds returns every document kind, the full report first and then in the
// order of the commands.
func Kinds() []Kind {
	return slices.Clone(kinds)
}

// Lookup resolves a kind by name, ignoring case, so that a user can type
// `allbctl schema statusports`.
func Lookup(name string) (Kind, error) {
	for _, kind := range kinds {
		if strings.EqualFold(string(kind), name) {
			return kind, nil
		}
	}
	return "", fmt.Errorf("%w %q", ErrUnknownKind, name)
}

// FileName is the name of the kind's schema file, both under schemas/output
// and where the schemas are published.
func (k Kind) FileName() string {
	return string(k) + schemaSuffix
}

// ID is the kind's schema $id: the URL it is published at.
func (k Kind) ID() string {
	return BaseURL + k.FileName()
}

// Files returns the name of every embedded schema file, sorted.
func Files() ([]string, error) {
	names, err := fs.Glob(schemafiles.FS, "*"+schemaSuffix)
	if err != nil {
		return nil, fmt.Errorf("listing embedded schemas: %w", err)
	}
	slices.Sort(names)
	return names, nil
}

// File returns the content of one embedded schema file.
func File(name string) ([]byte, error) {
	content, err := schemafiles.FS.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("reading embedded schema: %w", err)
	}
	return content, nil
}

// Schema returns the JSON Schema of a kind, exactly as published.
func Schema(kind Kind) ([]byte, error) {
	if !slices.Contains(kinds, kind) {
		return nil, fmt.Errorf("%w %q", ErrUnknownKind, string(kind))
	}
	return File(kind.FileName())
}

// Bundle returns every schema in one compound schema document: each schema
// is embedded under $defs with its own $id, so the references between them
// resolve without fetching anything, and the bundle itself accepts a
// document of any kind.
func Bundle() ([]byte, error) {
	names, err := Files()
	if err != nil {
		return nil, err
	}

	defs := make(map[string]json.RawMessage, len(names))
	for _, name := range names {
		content, err := File(name)
		if err != nil {
			return nil, err
		}
		defs[name] = content
	}

	oneOf := make([]map[string]string, 0, len(kinds))
	for _, kind := range kinds {
		oneOf = append(oneOf, map[string]string{"$ref": kind.FileName()})
	}

	// A struct, not a map, so that the keys keep this order.
	bundle := struct {
		Schema      string                     `json:"$schema"`
		ID          string                     `json:"$id"`
		Title       string                     `json:"title"`
		Description string                     `json:"description"`
		OneOf       []map[string]string        `json:"oneOf"`
		Defs        map[string]json.RawMessage `json:"$defs"`
	}{
		Schema:      draft2020URL,
		ID:          BaseURL + BundleFile,
		Title:       "allbctl output",
		Description: bundleComment,
		OneOf:       oneOf,
		Defs:        defs,
	}

	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(bundle); err != nil {
		return nil, fmt.Errorf("encoding the schema bundle: %w", err)
	}
	return out.Bytes(), nil
}

// noRemoteSchemas refuses to load anything that was not embedded: validation
// must never reach for the network.
type noRemoteSchemas struct{}

func (noRemoteSchemas) Load(url string) (any, error) {
	return nil, fmt.Errorf("schema %s is not embedded in allbctl", url)
}

// Compiler returns a JSON Schema compiler that knows every embedded schema
// by its $id and nothing else.
func Compiler() (*jsonschema.Compiler, error) {
	names, err := Files()
	if err != nil {
		return nil, err
	}

	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(noRemoteSchemas{})
	compiler.AssertFormat()
	for _, name := range names {
		content, err := File(name)
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(content))
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", name, err)
		}
		if err := compiler.AddResource(BaseURL+name, doc); err != nil {
			return nil, fmt.Errorf("registering %s: %w", name, err)
		}
	}
	return compiler, nil
}

// Validate checks a JSON document against the schema of kind. The error
// lists every violation.
func Validate(kind Kind, document []byte) error {
	if !slices.Contains(kinds, kind) {
		return fmt.Errorf("%w %q", ErrUnknownKind, string(kind))
	}
	compiler, err := Compiler()
	if err != nil {
		return err
	}
	schema, err := compiler.Compile(kind.ID())
	if err != nil {
		return fmt.Errorf("compiling the %s schema: %w", kind, err)
	}

	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(document))
	if err != nil {
		return fmt.Errorf("parsing the %s document: %w", kind, err)
	}
	if err := schema.Validate(instance); err != nil {
		return fmt.Errorf("%s document does not match its schema: %w", kind, err)
	}
	return nil
}
