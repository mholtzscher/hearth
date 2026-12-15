// Package automationsv1 contains shared Automation HTTP conformance examples.
package automationsv1

import _ "embed"

// Revisions exercises concurrent changes and retries against one Automation.
//
//go:embed revisions.json
var Revisions []byte

// Changes exercises ordered changes against unsaved Automation drafts.
//
//go:embed changes.json
var Changes []byte
