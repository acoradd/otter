package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
)

// Environment is an environment of a workspace.
type Environment struct {
	ID          int64
	WorkspaceID int64
	Name        string
	// Color is one of EnvColors, or "" for the colour its name suggests
	// (DefaultEnvColor).
	Color string
}

// EnvColors are the colours an environment's dot can take.
var EnvColors = []string{"gray", "green", "teal", "blue", "violet", "pink", "red", "orange", "yellow"}

var (
	stagingName = regexp.MustCompile(`pr[ée]-?prod|stag|uat|recette|\brec\b|\bqa\b|test`)
	prodName    = regexp.MustCompile(`prod|\bprd\b|live`)
	localName   = regexp.MustCompile(`local|dev`)
)

// DefaultEnvColor is the colour an environment's name suggests: red for
// production, orange for staging, grey for local, teal otherwise.
func DefaultEnvColor(name string) string {
	n := strings.ToLower(name)
	switch {
	case stagingName.MatchString(n):
		return "orange"
	case prodName.MatchString(n):
		return "red"
	case localName.MatchString(n):
		return "gray"
	}
	return "teal"
}

// ShownColor is the colour of the environment's dot.
func (e Environment) ShownColor() string {
	if e.Color != "" {
		return e.Color
	}
	return DefaultEnvColor(e.Name)
}

// EnvVar is a variable of an environment, in its order. Secret values are
// stored encrypted (docs/specs/scope-v1.md, section 11).
type EnvVar struct {
	Key     string
	Value   string
	Secret  bool
	Enabled bool
	// Locked: a secret that cannot be decrypted here (another machine, a
	// keyring reset). Its Value is empty; it must be entered again.
	Locked bool
}

// varKey is the variable name syntax of {{name}} (scope-v1.md, section 4).
var varKey = regexp.MustCompile(`^[\w.\-]+$`)

// Environments lists the environments of a workspace in their order.
func (d *DB) Environments(ctx context.Context, workspaceID int64) ([]Environment, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT id, workspace_id, name, color FROM environment WHERE workspace_id = ? ORDER BY seq, id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Environment{}
	for rows.Next() {
		var e Environment
		if err := rows.Scan(&e.ID, &e.WorkspaceID, &e.Name, &e.Color); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}

// Environment returns an environment, NOT_FOUND when it does not exist.
func (d *DB) Environment(ctx context.Context, id int64) (Environment, error) {
	e := Environment{ID: id}
	err := d.db.QueryRowContext(ctx, `SELECT workspace_id, name, color FROM environment WHERE id = ?`, id).
		Scan(&e.WorkspaceID, &e.Name, &e.Color)
	if errors.Is(err, sql.ErrNoRows) {
		return Environment{}, apperr.New(apperr.NotFound)
	}
	return e, err
}

// CreateEnvironment adds an empty environment at the end of the workspace's
// list and returns its ID.
func (d *DB) CreateEnvironment(ctx context.Context, workspaceID int64, name string) (int64, error) {
	name, err := cleanName(name)
	if err != nil {
		return 0, err
	}
	var id int64
	err = d.tx(ctx, func(tx *sql.Tx) error {
		if err := exists(ctx, tx, `SELECT 1 FROM workspace WHERE id = ?`, workspaceID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO environment (workspace_id, name, seq)
			 VALUES (?, ?, (SELECT COALESCE(MAX(seq), -1) + 1 FROM environment WHERE workspace_id = ?))`,
			workspaceID, name, workspaceID)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// RenameEnvironment renames an environment.
func (d *DB) RenameEnvironment(ctx context.Context, id int64, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	return mustAffect(d.db.ExecContext(ctx, `UPDATE environment SET name = ? WHERE id = ?`, name, id))
}

// DuplicateEnvironment copies an environment with its variables and colour,
// named "name (2)" (or the next free number), at the end of the list, and
// returns the copy's ID.
func (d *DB) DuplicateEnvironment(ctx context.Context, id int64) (int64, error) {
	var copyID int64
	err := d.tx(ctx, func(tx *sql.Tx) error {
		var ws int64
		var name, color string
		err := tx.QueryRowContext(ctx, `SELECT workspace_id, name, color FROM environment WHERE id = ?`, id).Scan(&ws, &name, &color)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.New(apperr.NotFound)
		}
		if err != nil {
			return err
		}
		taken := map[string]bool{}
		rows, err := tx.QueryContext(ctx, `SELECT name FROM environment WHERE workspace_id = ?`, ws)
		if err != nil {
			return err
		}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return err
			}
			taken[strings.ToLower(n)] = true
		}
		rows.Close()
		taken[strings.ToLower(name)] = true
		res, err := tx.ExecContext(ctx,
			`INSERT INTO environment (workspace_id, name, color, seq)
			 VALUES (?, ?, ?, (SELECT COALESCE(MAX(seq), -1) + 1 FROM environment WHERE workspace_id = ?))`,
			ws, freeName(name, taken), color, ws)
		if err != nil {
			return err
		}
		if copyID, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO env_var (environment_id, seq, key, value, secret, enabled)
			 SELECT ?, seq, key, value, secret, enabled FROM env_var WHERE environment_id = ? ORDER BY seq, id`, copyID, id)
		return err
	})
	return copyID, err
}

// SetEnvironmentColor sets the colour of an environment's dot: one of
// EnvColors, or "" for the colour its name suggests.
func (d *DB) SetEnvironmentColor(ctx context.Context, id int64, color string) error {
	if color != "" && !slices.Contains(EnvColors, color) {
		return apperr.New(apperr.InvalidInput).With("color", color)
	}
	return mustAffect(d.db.ExecContext(ctx, `UPDATE environment SET color = ? WHERE id = ?`, color, id))
}

// DeleteEnvironment deletes an environment and its variables. A workspace
// where it was active is left without an active environment.
func (d *DB) DeleteEnvironment(ctx context.Context, id int64) error {
	return mustAffect(d.db.ExecContext(ctx, `DELETE FROM environment WHERE id = ?`, id))
}

// EnvVars returns the variables of an environment in their order.
func (d *DB) EnvVars(ctx context.Context, envID int64) ([]EnvVar, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT key, value, secret, enabled FROM env_var WHERE environment_id = ? ORDER BY seq, id`, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []EnvVar{}
	for rows.Next() {
		var v EnvVar
		if err := rows.Scan(&v.Key, &v.Value, &v.Secret, &v.Enabled); err != nil {
			return nil, err
		}
		if v.Secret && d.cipher != nil {
			plain, err := d.cipher.Decrypt(v.Value)
			if err != nil {
				v.Value, v.Locked = "", true
			} else {
				v.Value = plain
			}
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

// SetEnvVars replaces the variables of an environment, in the given order.
// Keys are trimmed; rows with neither key nor value are dropped; a key
// outside [\w.-]+ is refused with INVALID_VAR_KEY (param key).
func (d *DB) SetEnvVars(ctx context.Context, envID int64, vars []EnvVar) error {
	clean := make([]EnvVar, 0, len(vars))
	for _, v := range vars {
		v.Key = strings.TrimSpace(v.Key)
		if v.Key == "" && v.Value == "" {
			continue
		}
		if !varKey.MatchString(v.Key) {
			return apperr.New(CodeInvalidVarKey).With("key", v.Key)
		}
		clean = append(clean, v)
	}
	clean, err := d.sealSecrets(ctx, envID, clean)
	if err != nil {
		return err
	}
	return d.tx(ctx, func(tx *sql.Tx) error {
		if err := exists(ctx, tx, `SELECT 1 FROM environment WHERE id = ?`, envID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM env_var WHERE environment_id = ?`, envID); err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx,
			`INSERT INTO env_var (environment_id, seq, key, value, secret, enabled) VALUES (?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for i, v := range clean {
			if _, err := stmt.ExecContext(ctx, envID, i, v.Key, v.Value, v.Secret, v.Enabled); err != nil {
				return err
			}
		}
		return nil
	})
}

// sealSecrets encrypts the secret values before they are written. A secret
// the user did not change (or a locked one left empty) keeps what is stored.
func (d *DB) sealSecrets(ctx context.Context, envID int64, vars []EnvVar) ([]EnvVar, error) {
	stored := map[string]string{}
	if rows, err := d.db.QueryContext(ctx, `SELECT key, value FROM env_var WHERE environment_id = ? AND secret = 1`, envID); err == nil {
		for rows.Next() {
			var k, v string
			if rows.Scan(&k, &v) == nil {
				stored[k] = v
			}
		}
		rows.Close()
	}
	out := make([]EnvVar, len(vars))
	for i, v := range vars {
		out[i] = v
		if !v.Secret || d.cipher == nil {
			continue
		}
		if old, ok := stored[v.Key]; ok {
			// A locked secret left empty, or a secret not changed, keeps what
			// is stored: no keyring needed to save the other variables.
			if v.Locked && v.Value == "" {
				out[i].Value = old
				continue
			}
			if plain, err := d.cipher.Decrypt(old); err == nil && plain == v.Value {
				out[i].Value = old
				continue
			}
		}
		sealed, err := d.cipher.Encrypt(v.Value)
		if err != nil {
			return nil, err
		}
		out[i].Value = sealed
	}
	return out, nil
}

// EncryptPlainSecrets encrypts the secret values saved before Otter
// encrypted them. It does nothing without a cipher.
func (d *DB) EncryptPlainSecrets(ctx context.Context, isEncrypted func(string) bool) error {
	if d.cipher == nil {
		return nil
	}
	rows, err := d.db.QueryContext(ctx, `SELECT id, value FROM env_var WHERE secret = 1`)
	if err != nil {
		return err
	}
	type plain struct {
		id    int64
		value string
	}
	var todo []plain
	for rows.Next() {
		var p plain
		if err := rows.Scan(&p.id, &p.value); err != nil {
			rows.Close()
			return err
		}
		if !isEncrypted(p.value) {
			todo = append(todo, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(todo) == 0 {
		return err
	}
	return d.tx(ctx, func(tx *sql.Tx) error {
		for _, p := range todo {
			sealed, err := d.cipher.Encrypt(p.value)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE env_var SET value = ? WHERE id = ?`, sealed, p.id); err != nil {
				return err
			}
		}
		return nil
	})
}

// exists returns NOT_FOUND when the query finds no row.
func exists(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	var one int
	err := tx.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.New(apperr.NotFound)
	}
	return err
}
