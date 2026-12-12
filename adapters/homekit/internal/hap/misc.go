// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"crypto/md5" //nolint:gosec // Preserve existing HAP configuration hashes and accessory IDs.
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"strings"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/accessory"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/ed25519"
)

func configHash(as []*accessory.A) []byte {
	data := struct {
		As []*accessory.A `json:"accessories"`
	}{
		As: as,
	}

	b, err := json.Marshal(data)
	if err != nil {
		panic(err.Error())
	}

	val := map[string]any{}
	if err = json.Unmarshal(b, &val); err != nil {
		panic(err.Error())
	}

	deleteField(val, "value")

	if b, err = json.Marshal(val); err != nil {
		panic(err.Error())
	}

	digest := md5.Sum(b) //nolint:gosec // Must match persisted configuration hashes across upgrades.
	return digest[:]
}

func deleteField(val any, field string) {
	switch v := val.(type) {
	case map[string]any:
		delete(v, field)
		for _, item := range v {
			deleteField(item, field)
		}
	case []any:
		for _, item := range v {
			deleteField(item, field)
		}
	}
}

// generateKeyPair generates a random public and private key pair.
func generateKeyPair() (KeyPair, error) {
	str := randHex()
	public, private, err := ed25519.GenerateKey(str)
	return KeyPair{public[:], private[:]}, err
}

// randHex returns a random hex string.
func randHex() string {
	var b [16]byte
	// Read might block
	// > crypto/rand: blocked for 60 seconds waiting to read random data from the kernel
	// > https://github.com/golang/go/commit/1961d8d72a53e780effa18bfa8dbe4e4282df0b2
	_, err := rand.Read(b[:])
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// mac48Address returns a MAC-48-like address from the argument string.
func mac48Address(input string) string {
	const addressBytes = 6
	digest := md5.Sum([]byte(input)) //nolint:gosec // Paired controllers rely on the existing accessory ID.
	return strings.ToUpper(net.HardwareAddr(digest[:addressBytes]).String())
}
