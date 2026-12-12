// Modified by Hearth; see HEARTH.md in the HAP source root.

package curve25519

import (
	"crypto/rand"

	"golang.org/x/crypto/curve25519"
)

func GenerateKeyPair() ([32]byte, [32]byte) {
	var public, private [32]byte
	rand.Read(private[:])
	curve25519.ScalarBaseMult(&public, &private)
	return public, private
}

// SharedSecret returns a Curve25519 shared secret derived from privateKey and otherPublicKey.
func SharedSecret(privateKey, otherPublicKey [32]byte) [32]byte {
	secret, err := curve25519.X25519(privateKey[:], otherPublicKey[:])
	if err != nil {
		// Preserve ScalarMult's all-zero result for low-order points.
		return [32]byte{}
	}

	return [32]byte(secret)
}
