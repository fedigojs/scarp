package database

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"

	"github.com/zalando/go-keyring"
)

const keyringService = "Scarp Databases"

// secretStore keeps database passwords and SSH secrets.
type secretStore interface {
	Get(key string) (string, bool, error)
	Set(key, value string) error
	Delete(key string) error
}

// keychainStore keeps secrets in the OS keychain. When no keychain is available (a Linux box
// without Secret Service), it falls back to a 0600 JSON file, which is also where versions
// before the keychain kept passwords. Reads are cached: an ad-hoc signed build would otherwise
// show a Keychain prompt on every connect.
type keychainStore struct {
	mu    sync.Mutex
	path  func() (string, error)
	cache map[string]string
	// kr is the keychain; swapped in tests.
	kr interface {
		Get(service, user string) (string, error)
		Set(service, user, password string) error
		Delete(service, user string) error
	}
}

type osKeyring struct{}

func (osKeyring) Get(s, u string) (string, error) { return keyring.Get(s, u) }
func (osKeyring) Set(s, u, p string) error        { return keyring.Set(s, u, p) }
func (osKeyring) Delete(s, u string) error        { return keyring.Delete(s, u) }

func newKeychainStore(path func() (string, error)) *keychainStore {
	return &keychainStore{path: path, cache: map[string]string{}, kr: osKeyring{}}
}

func (k *keychainStore) readFile() (map[string]string, string, error) {
	p, err := k.path()
	if err != nil {
		return nil, "", err
	}
	m := map[string]string{}
	if err := readJSON(p, &m); err != nil {
		return nil, p, err
	}
	return m, p, nil
}

func (k *keychainStore) writeFile(p string, m map[string]string) error {
	if len(m) == 0 {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeJSON(p, m, 0o600)
}

// fileValue reports a secret kept in the fallback file.
func (k *keychainStore) fileValue(key string) (string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	m, _, err := k.readFile()
	if err != nil {
		return "", false
	}
	v, ok := m[key]
	return v, ok
}

// promote moves a file-kept secret into the keychain, when there is one.
func (k *keychainStore) promote(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	m, p, err := k.readFile()
	if err != nil {
		return
	}
	v, ok := m[key]
	if !ok {
		return
	}
	if v != "" {
		if err := k.kr.Set(keyringService, key, v); err != nil {
			return
		}
		k.cache[key] = v
	}
	delete(m, key)
	_ = k.writeFile(p, m)
}

func (k *keychainStore) Get(key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v, ok := k.cache[key]; ok {
		return v, true, nil
	}
	v, err := k.kr.Get(keyringService, key)
	if err == nil {
		k.cache[key] = v
		return v, true, nil
	}
	m, _, ferr := k.readFile()
	if ferr == nil {
		if v, ok := m[key]; ok {
			k.cache[key] = v
			return v, true, nil
		}
	}
	if errors.Is(err, keyring.ErrNotFound) {
		return "", false, nil
	}
	if ferr != nil {
		return "", false, ferr
	}
	return "", false, nil
}

func (k *keychainStore) Set(key, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	m, p, ferr := k.readFile()
	if err := k.kr.Set(keyringService, key, value); err != nil {
		// No usable keychain: keep it in the 0600 file.
		if ferr != nil {
			return ferr
		}
		m[key] = value
		if err := k.writeFile(p, m); err != nil {
			return err
		}
		k.cache[key] = value
		return nil
	}
	k.cache[key] = value
	if ferr == nil {
		if _, ok := m[key]; ok {
			delete(m, key)
			_ = k.writeFile(p, m)
		}
	}
	return nil
}

func (k *keychainStore) Delete(key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.cache, key)
	// With no keychain at all there is nothing to delete there; the file below still counts.
	// But a keychain that has the password and refuses to remove it is an error: the
	// connection would be gone and its password left behind.
	if err := k.kr.Delete(keyringService, key); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		if _, gerr := k.kr.Get(keyringService, key); gerr == nil {
			return fmt.Errorf("remove the saved password from the keychain: %w", err)
		}
	}
	m, p, err := k.readFile()
	if err != nil {
		return err
	}
	if _, ok := m[key]; ok {
		delete(m, key)
		return k.writeFile(p, m)
	}
	return nil
}

// SecretStorage names where saved passwords go, for the connection dialog.
func (s *Service) SecretStorage() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS Keychain"
	case "windows":
		return "Windows Credential Manager"
	default:
		return "the system keyring"
	}
}
