package chacha20poly1305_test

import (
	"bytes"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"

	hapcipher "github.com/mholtzscher/hearth/adapters/homekit/internal/hap/chacha20poly1305"
)

func TestHAPFrameNonce(t *testing.T) {
	t.Parallel()

	key := []byte("0123456789abcdef0123456789abcdef")
	nonce := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	message := []byte("hello")
	length := []byte{5, 0}

	aead, err := chacha20poly1305.New(key)
	if err != nil {
		t.Fatal(err)
	}
	wireNonce := []byte{0, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}
	frame := aead.Seal(nil, wireNonce, message, length)
	wantCiphertext := frame[:len(message)]
	wantMAC := [16]byte(frame[len(message):])

	ciphertext, mac, err := hapcipher.EncryptAndSeal(key, nonce, message, length)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ciphertext, wantCiphertext) || mac != wantMAC {
		t.Errorf("got ciphertext and tag %x %x, want %x %x", ciphertext, mac, wantCiphertext, wantMAC)
	}

	plaintext, err := hapcipher.DecryptAndVerify(key, nonce, wantCiphertext, wantMAC, length)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(plaintext, message) {
		t.Errorf("got plaintext %q, want %q", plaintext, message)
	}
}
