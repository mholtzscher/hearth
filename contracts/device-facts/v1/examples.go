// Package devicefactsv1 holds synthetic Device Fact examples shared by Core and the dashboard.
package devicefactsv1

import _ "embed"

// Observation is an applied Observation publication with broker delivery metadata.
//
//go:embed observation.json
var Observation []byte
