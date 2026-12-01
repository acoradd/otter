package secrets

import (
	"errors"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/apperr"
)

// memory is a keyring in memory; broken makes it fail like a missing one.
type memory struct {
	values map[string]string
	broken bool
}

func newMemory() *memory { return &memory{values: map[string]string{}} }

func (m *memory) Get(service, user string) (string, error) {
	if m.broken {
		return "", errors.New("no secret service")
	}
	v, ok := m.values[service+"/"+user]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (m *memory) Set(service, user, value string) error {
	if m.broken {
		return errors.New("no secret service")
	}
	m.values[service+"/"+user] = value
	return nil
}

func TestRoundTrip(t *testing.T) {
	k := newMemory()
	v := NewVault(k)
	for _, plain := range []string{"s3cr3t", "", "é and 🔑", strings.Repeat("x", 10000)} {
		sealed, err := v.Encrypt(plain)
		if err != nil {
			t.Fatal(err)
		}
		if !IsEncrypted(sealed) || (plain != "" && strings.Contains(sealed, plain)) {
			t.Fatalf("sealed %q", sealed)
		}
		got, err := NewVault(k).Decrypt(sealed) // another vault, same keyring
		if err != nil || got != plain {
			t.Fatalf("Decrypt = %q, %v", got, err)
		}
	}
	a, _ := v.Encrypt("same")
	b, _ := v.Encrypt("same")
	if a == b {
		t.Error("each encryption uses its own nonce")
	}
	if len(k.values) != 1 {
		t.Errorf("one key is stored: %v", k.values)
	}
}

func TestPlainValuesPassThrough(t *testing.T) {
	got, err := NewVault(newMemory()).Decrypt("saved before encryption")
	if err != nil || got != "saved before encryption" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
}

func TestAnotherKeyCannotRead(t *testing.T) {
	sealed, _ := NewVault(newMemory()).Encrypt("s3cr3t")
	_, err := NewVault(newMemory()).Decrypt(sealed)
	if apperr.CodeOf(err) != CodeUnreadable {
		t.Fatalf("error = %v", err)
	}
	_, err = NewVault(newMemory()).Decrypt(prefix + "not base64!")
	if apperr.CodeOf(err) != CodeUnreadable {
		t.Fatalf("error = %v", err)
	}
}

func TestNoKeyring(t *testing.T) {
	k := newMemory()
	k.broken = true
	v := NewVault(k)
	if v.Available() {
		t.Error("no keyring: not available")
	}
	_, err := v.Encrypt("x")
	if apperr.CodeOf(err) != CodeKeyringUnavailable {
		t.Fatalf("error = %v", err)
	}
	// A plain value can still be read.
	if got, err := v.Decrypt("plain"); err != nil || got != "plain" {
		t.Errorf("Decrypt plain = %q, %v", got, err)
	}
	k.values[service+"/"+user] = "garbage"
	k.broken = false
	if NewVault(k).Available() {
		t.Error("a key that is not 32 bytes is refused")
	}
}
