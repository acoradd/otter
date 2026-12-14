package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
)

// ChainFolder is a folder of a request's chain with its own variables and
// headers.
type ChainFolder struct {
	ID      int64
	Name    string
	Vars    []Var
	Headers []Header
}

// chainCTE walks from a folder up to the root; depth 0 is the folder.
const chainCTE = `WITH RECURSIVE chain(id, parent_id, depth) AS (
  SELECT id, parent_id, 0 FROM folder WHERE id = ?
  UNION ALL
  SELECT f.id, f.parent_id, c.depth + 1 FROM folder f JOIN chain c ON f.id = c.parent_id
) `

// FolderChain returns the folders from the root down to folderID, with
// their enabled and disabled variables and headers: one query per kind
// (docs/specs/scope-v1.md, section 4).
func (d *DB) FolderChain(ctx context.Context, folderID int64) ([]ChainFolder, error) {
	rows, err := d.db.QueryContext(ctx, chainCTE+
		`SELECT f.id, f.name FROM chain c JOIN folder f ON f.id = c.id ORDER BY c.depth DESC`, folderID)
	if err != nil {
		return nil, err
	}
	var chain []ChainFolder
	index := map[int64]int{}
	for rows.Next() {
		var f ChainFolder
		if err := rows.Scan(&f.ID, &f.Name); err != nil {
			rows.Close()
			return nil, err
		}
		f.Vars, f.Headers = []Var{}, []Header{}
		index[f.ID] = len(chain)
		chain = append(chain, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = d.db.QueryContext(ctx, chainCTE+
		`SELECT c.id, x.key, x.value, x.enabled FROM chain c JOIN folder_var x ON x.folder_id = c.id
		 ORDER BY c.depth DESC, x.seq, x.id`, folderID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var v Var
		if err := rows.Scan(&id, &v.Key, &v.Value, &v.Enabled); err != nil {
			rows.Close()
			return nil, err
		}
		f := &chain[index[id]]
		f.Vars = append(f.Vars, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = d.db.QueryContext(ctx, chainCTE+
		`SELECT c.id, x.key, x.value, x.mode, x.enabled FROM chain c JOIN folder_header x ON x.folder_id = c.id
		 ORDER BY c.depth DESC, x.seq, x.id`, folderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var h Header
		var mode string
		if err := rows.Scan(&id, &h.Key, &h.Value, &mode, &h.Enabled); err != nil {
			return nil, err
		}
		h.Ignore = mode == "ignore"
		f := &chain[index[id]]
		f.Headers = append(f.Headers, h)
	}
	return chain, rows.Err()
}

// RuntimeVars returns the runtime variables of a workspace for an
// environment (0: none active), by name.
func (d *DB) RuntimeVars(ctx context.Context, workspaceID, envID int64) ([]Var, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT key, value FROM runtime_var WHERE workspace_id = ? AND environment_id = ? ORDER BY key`, workspaceID, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Var{}
	for rows.Next() {
		v := Var{Enabled: true}
		if err := rows.Scan(&v.Key, &v.Value); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

// DeleteRuntimeVar deletes a runtime variable of a workspace for an
// environment (0: none active).
func (d *DB) DeleteRuntimeVar(ctx context.Context, workspaceID, envID int64, key string) error {
	return mustAffect(d.db.ExecContext(ctx,
		`DELETE FROM runtime_var WHERE workspace_id = ? AND environment_id = ? AND key = ?`, workspaceID, envID, key))
}

// RuntimeVar is a runtime variable with the request whose script set it.
type RuntimeVar struct {
	Key   string
	Value string
	// RequestID is 0 when the request was deleted since; RequestName is then "".
	RequestID   int64
	RequestName string
	// SetAt is when it was set, in Unix milliseconds.
	SetAt int64
}

// RuntimeVarList returns the runtime variables of a workspace for an
// environment (0: none active), by name, with the request that set each.
func (d *DB) RuntimeVarList(ctx context.Context, workspaceID, envID int64) ([]RuntimeVar, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT v.key, v.value, COALESCE(r.id, 0), COALESCE(r.name, ''), v.set_at
		 FROM runtime_var v LEFT JOIN request r ON r.id = v.request_id
		 WHERE v.workspace_id = ? AND v.environment_id = ? ORDER BY v.key`, workspaceID, envID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []RuntimeVar{}
	for rows.Next() {
		var v RuntimeVar
		if err := rows.Scan(&v.Key, &v.Value, &v.RequestID, &v.RequestName, &v.SetAt); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

// SetRuntimeVar sets a runtime variable of a workspace for an environment
// (0: none active): scripts write them, they win over every other source.
// requestID is the request whose script set it (0: none), at when.
func (d *DB) SetRuntimeVar(ctx context.Context, workspaceID, envID int64, key, value string, requestID int64, at time.Time) error {
	if !varKey.MatchString(key) {
		return apperr.New(CodeInvalidVarKey).With("key", key)
	}
	_, err := d.db.ExecContext(ctx,
		`INSERT INTO runtime_var (workspace_id, environment_id, key, value, request_id, set_at) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (workspace_id, environment_id, key) DO UPDATE
		 SET value = excluded.value, request_id = excluded.request_id, set_at = excluded.set_at`,
		workspaceID, envID, key, value, sql.Null[int64]{V: requestID, Valid: requestID != 0}, at.UnixMilli())
	return err
}

// ClearRuntimeVars deletes every runtime variable of a workspace for an
// environment (0: none active).
func (d *DB) ClearRuntimeVars(ctx context.Context, workspaceID, envID int64) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM runtime_var WHERE workspace_id = ? AND environment_id = ?`, workspaceID, envID)
	return err
}

// FolderPathIDs returns the IDs of the folders from the root down to a
// folder, itself included: what the tree opens to show a node.
func (d *DB) FolderPathIDs(ctx context.Context, folderID int64) ([]int64, error) {
	ids := []int64{}
	err := each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	}, chainCTE+`SELECT c.id FROM chain c ORDER BY c.depth DESC`, folderID)
	return ids, err
}
