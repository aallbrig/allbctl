// Package schemafiles embeds the hand-written JSON Schemas of allbctl's
// machine-readable output. It exists only because go:embed cannot reach
// outside its own directory; use pkg/outputschema to look schemas up.
package schemafiles

import "embed"

// FS holds every *.schema.json file of this directory.
//
//go:embed *.schema.json
var FS embed.FS
