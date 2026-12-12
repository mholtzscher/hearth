// Modified by Hearth; see HEARTH.md in the HAP source root.

package chacha20poly1305

import (
	"errors"

	"golang.org/x/crypto/chacha20poly1305"
)

const hapNonceSize = 8

func paddedNonce(nonce []byte) [chacha20poly1305.NonceSize]byte {
	var buf [chacha20poly1305.NonceSize]byte
	copy(buf[4:], nonce)
	return buf
}

// DecryptAndVerify verifies the Poly1305 tag and decrypts the message using an 8-byte HAP nonce.
func DecryptAndVerify(key, nonce, message []byte, mac [16]byte, add []byte) ([]byte, error) {
	if len(key) != chacha20poly1305.KeySize {
		return nil, errors.New("chacha20poly1305: invalid key size")
	}
	if len(nonce) != hapNonceSize {
		return nil, errors.New("chacha20poly1305: invalid nonce size")
	}

	buf := paddedNonce(nonce)
	aeadOut := make([]byte, len(message))

	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, err
	}

	return aead.Open(aeadOut[:0], buf[:], append(message, mac[:]...), add)
}

// EncryptAndSeal encrypts the message using an 8-byte HAP nonce and returns its Poly1305 tag.
func EncryptAndSeal(key, nonce, message []byte, add []byte) ([]byte /*encrypted*/, [16]byte /*mac*/, error) {
	var mac [chacha20poly1305.Overhead]byte
	if len(key) != chacha20poly1305.KeySize {
		return nil, mac, errors.New("chacha20poly1305: invalid key size")
	}
	if len(nonce) != hapNonceSize {
		return nil, mac, errors.New("chacha20poly1305: invalid nonce size")
	}

	buf := paddedNonce(nonce)

	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, mac, err
	}

	var aeadOut = make([]byte, len(message)+chacha20poly1305.Overhead)
	aeadOut = aead.Seal(aeadOut[:0], buf[:], message, add)
	copy(mac[:], aeadOut[len(message):])
	return aeadOut[:len(message)], mac, nil
}
