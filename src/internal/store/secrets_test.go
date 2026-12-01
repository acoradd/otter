package store

import (
	"errors"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/apperr"
)

// rot is a toy cipher: "enc:" + reversed text; it fails to decrypt what
// another one wrote ("other:").
type rot struct{ broken bool }

func (r rot) Encrypt(plain string) (string, error) {
	if r.broken {
		return "", apperr.New("KEYRING_UNAVAILABLE")
	}
	return "enc:" + reverse(plain), nil
}

func (r rot) Decrypt(stored string) (string, error) {
	switch {
	case strings.HasPrefix(stored, "other:"):
		return "", errors.New("wrong key")
	case strings.HasPrefix(stored, "enc:"):
		return reverse(strings.TrimPrefix(stored, "enc:")), nil
	}
	return stored, nil
}

func reverse(s string) string {
	b := []rune(s)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

func rawValue(t *testing.T, db *DB, key string) string {
	t.Helper()
	var v string
	if err := db.db.QueryRowContext(ctx, `SELECT value FROM env_var WHERE key = ?`, key).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSecretsAreEncrypted(t *testing.T) {
	db := open(t)
	db.SetCipher(rot{})
	ws, _ := db.CreateWorkspace(ctx, "API")
	env, _ := db.CreateEnvironment(ctx, ws, "dev")
	if err := db.SetEnvVars(ctx, env, []EnvVar{
		{Key: "token", Value: "s3cr3t", Secret: true, Enabled: true},
		{Key: "base", Value: "https://h", Enabled: true},
	}); err != nil {
		t.Fatal(err)
	}
	if got := rawValue(t, db, "token"); got != "enc:t3rc3s" {
		t.Errorf("stored %q: encrypted", got)
	}
	if got := rawValue(t, db, "base"); got != "https://h" {
		t.Errorf("stored %q: plain values stay plain", got)
	}
	vars, _ := db.EnvVars(ctx, env)
	if vars[0].Value != "s3cr3t" || vars[0].Locked {
		t.Errorf("read back %+v", vars[0])
	}

	// A secret written with another key is locked, and kept when saved untouched.
	db.db.ExecContext(ctx, `UPDATE env_var SET value = 'other:xyz' WHERE key = 'token'`)
	vars, _ = db.EnvVars(ctx, env)
	if !vars[0].Locked || vars[0].Value != "" {
		t.Fatalf("locked = %+v", vars[0])
	}
	if err := db.SetEnvVars(ctx, env, vars); err != nil {
		t.Fatal(err)
	}
	if got := rawValue(t, db, "token"); got != "other:xyz" {
		t.Errorf("an untouched locked secret is kept: %q", got)
	}
	vars[0].Value, vars[0].Locked = "new", false
	db.SetEnvVars(ctx, env, vars)
	if got := rawValue(t, db, "token"); got != "enc:wen" {
		t.Errorf("a secret entered again is encrypted: %q", got)
	}

	// Without a keyring, the other variables can still be saved…
	db.SetCipher(rot{broken: true})
	vars, _ = db.EnvVars(ctx, env)
	vars[1].Value = "https://changed"
	if err := db.SetEnvVars(ctx, env, vars); err != nil {
		t.Fatalf("an unchanged secret needs no keyring: %v", err)
	}
	if got := rawValue(t, db, "token"); got != "enc:wen" {
		t.Errorf("the unchanged secret is kept as stored: %q", got)
	}
	// …but a changed secret is not stored at all.
	err := db.SetEnvVars(ctx, env, []EnvVar{{Key: "token", Value: "x", Secret: true, Enabled: true}})
	wantCode(t, err, "KEYRING_UNAVAILABLE")
	if got := rawValue(t, db, "token"); got != "enc:wen" {
		t.Errorf("a refused save changes nothing: %q", got)
	}
}

func TestEncryptPlainSecrets(t *testing.T) {
	db := open(t)
	ws, _ := db.CreateWorkspace(ctx, "API")
	env, _ := db.CreateEnvironment(ctx, ws, "dev")
	db.SetEnvVars(ctx, env, []EnvVar{{Key: "token", Value: "old", Secret: true}, {Key: "plain", Value: "p"}}) // no cipher yet
	db.SetCipher(rot{})
	isEnc := func(s string) bool { return strings.HasPrefix(s, "enc:") }
	if err := db.EncryptPlainSecrets(ctx, isEnc); err != nil {
		t.Fatal(err)
	}
	if rawValue(t, db, "token") != "enc:dlo" || rawValue(t, db, "plain") != "p" {
		t.Errorf("token %q plain %q", rawValue(t, db, "token"), rawValue(t, db, "plain"))
	}
	if err := db.EncryptPlainSecrets(ctx, isEnc); err != nil || rawValue(t, db, "token") != "enc:dlo" {
		t.Error("encrypting twice changes nothing")
	}
}

func TestWorkspaceNetwork(t *testing.T) {
	db := open(t)
	ws, _ := db.CreateWorkspace(ctx, "API")
	n, err := db.WorkspaceNetwork(ctx, ws)
	if err != nil || n != (Network{CookieJar: true}) {
		t.Fatalf("defaults = %+v, %v", n, err)
	}
	want := Network{ProxyURL: "http://proxy:3128", TLSInsecure: true, CACertPath: "/ca.pem", ClientCertPath: "/c.pem", ClientKeyPath: "/k.pem"}
	in := want
	in.ProxyURL, in.CACertPath = " http://proxy:3128 ", "/ca.pem "
	if err := db.SetWorkspaceNetwork(ctx, ws, in); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.WorkspaceNetwork(ctx, ws); got != want {
		t.Errorf("got %+v", got)
	}
	_, err = db.WorkspaceNetwork(ctx, 999)
	wantCode(t, err, apperr.NotFound)
	wantCode(t, db.SetWorkspaceNetwork(ctx, 999, want), apperr.NotFound)
}
