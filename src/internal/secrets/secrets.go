// Package secrets encrypts secret environment values with AES-GCM. The key
// is made on first use and kept in the OS keyring (Credential Manager,
// Keychain, Secret Service), never next to the database. Without a
// keyring, secrets cannot be saved: KEYRING_UNAVAILABLE.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"

	"github.com/acoradd/otter/src/internal/apperr"
)

const (
	// CodeKeyringUnavailable: the OS keyring cannot be read or written.
	CodeKeyringUnavailable apperr.Code = "KEYRING_UNAVAILABLE"
	// CodeUnreadable: a secret encrypted with another key (another machine,
	// a keyring that was reset). It must be entered again.
	CodeUnreadable apperr.Code = "SECRET_UNREADABLE"
)

// prefix marks an encrypted value: the version of the format.
const prefix = "otter:v1:"

// Keyring stores one value per name: the OS keyring, or a fake in tests.
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, value string) error
}

// ErrNotFound is what a Keyring returns for a name it does not hold.
var ErrNotFound = keyring.ErrNotFound

// OSKeyring is the operating system's keyring.
type OSKeyring struct{}

func (OSKeyring) Get(service, user string) (string, error) { return keyring.Get(service, user) }
func (OSKeyring) Set(service, user, value string) error    { return keyring.Set(service, user, value) }

const (
	service = "Otter"
	user    = "secrets-key"
)

// Vault encrypts and decrypts with the key of the keyring, read (or made)
// on first use.
type Vault struct {
	keyring Keyring

	mu   sync.Mutex
	aead cipher.AEAD
	err  error
}

func NewVault(k Keyring) *Vault { return &Vault{keyring: k} }

// Available tells whether secrets can be encrypted here.
func (v *Vault) Available() bool {
	_, err := v.cipher()
	return err == nil
}

func (v *Vault) cipher() (cipher.AEAD, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.aead != nil {
		return v.aead, nil
	}
	key, err := v.key()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	v.aead, err = cipher.NewGCM(block)
	return v.aead, err
}

// key reads the key from the keyring, or makes and stores one the first time.
func (v *Vault) key() ([]byte, error) {
	encoded, err := v.keyring.Get(service, user)
	if errors.Is(err, ErrNotFound) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := v.keyring.Set(service, user, base64.StdEncoding.EncodeToString(key)); err != nil {
			return nil, apperr.Wrap(CodeKeyringUnavailable, err)
		}
		return key, nil
	}
	if err != nil {
		return nil, apperr.Wrap(CodeKeyringUnavailable, err)
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, apperr.New(CodeKeyringUnavailable)
	}
	return key, nil
}

// Encrypt seals a value. The result is text, safe for a TEXT column.
func (v *Vault) Encrypt(plain string) (string, error) {
	aead, err := v.cipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value Encrypt sealed. A value without the mark is
// returned as it is: secrets saved before they were encrypted.
func (v *Vault) Decrypt(stored string) (string, error) {
	if !IsEncrypted(stored) {
		return stored, nil
	}
	aead, err := v.cipher()
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil || len(data) < aead.NonceSize() {
		return "", apperr.New(CodeUnreadable)
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], nil)
	if err != nil {
		return "", apperr.Wrap(CodeUnreadable, err)
	}
	return string(plain), nil
}

// IsEncrypted tells a sealed value from a plain one.
func IsEncrypted(stored string) bool { return strings.HasPrefix(stored, prefix) }
