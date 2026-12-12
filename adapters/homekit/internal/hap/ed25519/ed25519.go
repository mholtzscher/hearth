// Modified by Hearth; see HEARTH.md in the HAP source root.

package ed25519

import (
	"bytes"
	"crypto/ed25519"
	"fmt"
)

// ValidateSignature reports whether the signature is valid for the data and public key.
func ValidateSignature(key, data, signature []byte) bool {
	if len(key) != ed25519.PublicKeySize || len(signature) != ed25519.SignatureSize {
		return false
	}

	return ed25519.Verify(ed25519.PublicKey(key), data, signature)
}

// Signature returns the signature of data using the provided key.
func Signature(key, data []byte) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid size of key (%v)", len(key))
	}

	signature := ed25519.Sign(ed25519.PrivateKey(key), data)

	return signature, nil
}

// GenerateKey returns a key pair from the provided string, zero-padded if shorter than a seed.
func GenerateKey(str string) ([32]byte, [64]byte, error) {
	var public [32]byte
	var private [64]byte

	b := bytes.NewBufferString(str)
	if len(str) < ed25519.SeedSize {
		zeros := make([]byte, ed25519.SeedSize-len(str))
		b.Write(zeros)
	}

	pub, priv, err := ed25519.GenerateKey(bytes.NewReader(b.Bytes()))

	copy(public[:], pub)
	copy(private[:], priv)

	return public, private, err
}
