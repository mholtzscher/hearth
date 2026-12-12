// Package automationsv1 contains shared Automation HTTP conformance examples.
package automationsv1

import _ "embed"

// Revisions exercises concurrent changes and retries against one Automation.
//
//go:embed revisions.json
var Revisions []byte
