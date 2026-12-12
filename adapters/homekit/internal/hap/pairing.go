// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

// Pairing is the pairing of a controller with the server.
type Pairing struct {
	Name       string `json:"Name"`
	PublicKey  []byte `json:"PublicKey"`
	Permission byte   `json:"Permission"`
}
