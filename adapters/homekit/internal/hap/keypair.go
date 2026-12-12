// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

// KeyPair holds public and private key.
type KeyPair struct {
	Public  []byte `json:"Public"`
	Private []byte `json:"Private"`
}
