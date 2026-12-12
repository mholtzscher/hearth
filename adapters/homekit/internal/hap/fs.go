// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type fsStore struct {
	Path string
}

func NewFsStore(dir string) Store {
	// Prepare filesystem directory
	// Ensure that execute permission bit is set on all created dirs
	// Read http://unix.stackexchange.com/questions/21251/why-do-directories-need-the-executable-x-permission-to-be-opened
	err := os.MkdirAll(dir, 0o750)
	if err != nil {
		panic(err.Error())
	}

	return &fsStore{dir}
}

func (fs *fsStore) Set(key string, value []byte) error {
	//nolint:gosec // Preserve group read access for new HAP store files.
	return os.WriteFile(fs.filePathToFile(key), value, 0o640)
}

func (fs *fsStore) Get(key string) ([]byte, error) {
	return os.ReadFile(fs.filePathToFile(key))
}

// Delete removes the file for the corresponding key.
func (fs *fsStore) Delete(key string) error {
	return os.Remove(fs.filePathToFile(key))
}

func (fs *fsStore) KeysWithSuffix(suffix string) ([]string, error) {
	entries, err := os.ReadDir(fs.Path)
	if err != nil {
		return nil, err
	}

	var keys []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), suffix) {
			keys = append(keys, entry.Name())
		}
	}
	return keys, nil
}

func (fs *fsStore) filePathToFile(file string) string {
	return filepath.Join(fs.Path, sanitizeFilename(file))
}

type storer struct {
	Store
}

// migrate migrates data from previous versions.
func migrate(st *storer) error {
	s, _ := st.GetString("schema")
	switch s {
	case "": // schema is not set by previous hc version
		if err := migrateFromHc(st); err != nil {
			return err
		}
		if err := st.SetString("schema", "1"); err != nil {
			return err
		}
	case "1": // up to date
		break
	}

	return nil
}

func migrateFromHc(st *storer) error {
	ks, listErr := st.KeysWithSuffix(".entity")
	if listErr != nil {
		return listErr
	}

	for _, k := range ks {
		e, err := st.entityForKey(k)
		if err != nil {
			return err
		}

		if len(e.Name) == 0 || len(e.PublicKey) == 0 {
			// ignore
			continue
		}

		if len(e.PrivateKey) > 0 {
			kp := KeyPair{
				Public:  e.PublicKey,
				Private: e.PrivateKey,
			}
			if err = st.SaveKeyPair(kp); err != nil {
				return err
			}
		} else {
			p := Pairing{
				Name:       e.Name,
				PublicKey:  e.PublicKey,
				Permission: PermissionAdmin, // best guess
			}
			if err = st.SavePairing(p); err != nil {
				return err
			}
		}
	}

	return nil
}

func (st *storer) SetString(key string, value string) error {
	return st.Set(key, []byte(value))
}

func (st *storer) GetString(key string) (string, error) {
	b, err := st.Get(key)
	return string(b), err
}

func (st *storer) KeyPair() (KeyPair, error) {
	var kp KeyPair
	b, err := st.Get("keypair")
	if err != nil {
		return kp, err
	}

	err = json.Unmarshal(b, &kp)

	return kp, err
}

func (st *storer) SaveKeyPair(kp KeyPair) error {
	b, err := json.Marshal(&kp)
	if err != nil {
		return err
	}

	return st.Set("keypair", b)
}

func (st *storer) DeleteKeyPair(_ string) error {
	return st.Delete("keypair")
}

// Pairing returns the pairing with the given name.
func (st *storer) Pairing(name string) (Pairing, error) {
	return st.pairingForKey(keyForPairingName(name))
}

// SavePairing saves the given pairing.
func (st *storer) SavePairing(pairing Pairing) error {
	b, err := json.Marshal(&pairing)
	if err != nil {
		return err
	}

	return st.Set(keyForPairingName(pairing.Name), b)
}

// DeletePairing deletes the pairing with a given name.
func (st *storer) DeletePairing(name string) error {
	return st.Delete(keyForPairingName(name))
}

// Pairings returns all known pairings.
func (st *storer) Pairings() []Pairing {
	var arr []Pairing
	if ks, err := st.KeysWithSuffix(".pairing"); err == nil {
		for _, k := range ks {
			if p, readErr := st.pairingForKey(k); readErr == nil {
				arr = append(arr, p)
			}
		}
	}

	return arr
}

// entity is used in older versions to store public & private keys
// of the accessory and paired clients.
// Use Keypair and Pairing instead.
type entity struct {
	Name       string `json:"Name"`
	PublicKey  []byte `json:"PublicKey"`
	PrivateKey []byte `json:"PrivateKey"`
}

func (st *storer) pairingForKey(key string) (Pairing, error) {
	var p Pairing
	b, err := st.Get(key)
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	return p, err
}

func (st *storer) entityForKey(key string) (entity, error) {
	var e entity
	b, err := st.Get(key)
	if err == nil {
		err = json.Unmarshal(b, &e)
	}
	return e, err
}

func keyForPairingName(s string) string {
	return hex.EncodeToString([]byte(s)) + ".pairing"
}

// sanitizeFilename removes colons, which Windows disallows in file names.
func sanitizeFilename(filename string) string {
	return strings.ReplaceAll(filename, ":", "")
}
