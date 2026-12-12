// Package commandsv1 holds synthetic HTTP examples shared by Command tests.
package commandsv1

import _ "embed"

// Outcomes contains the response status and complete JSON body for each example.
//
//go:embed outcomes.json
var Outcomes string
