package store

import (
	"context"
	"database/sql"
	"errors"
)

// A workspace synced with a folder (docs/adr/0008-synced-folder.md). The
// store keeps which folder, and the files as last written or read: the
// base of the three-way comparison between the base, the disk and the
// database.

// SyncFile is a file of a synced folder as last written or read.
type SyncFile struct {
	// Path is relative to the folder, with forward slashes.
	Path string
	// UID is the folder's or request's uid; "" for otter.yml and the
	// environments.
	UID   string
	MTime int64 // Unix nanoseconds
	Size  int64
	// Hash is the SHA-256 of the content, in hex.
	Hash string
}

// SyncPath returns the folder a workspace is synced with, "" when none.
func (d *DB) SyncPath(ctx context.Context, workspaceID int64) (string, error) {
	var path string
	err := d.db.QueryRowContext(ctx, `SELECT path FROM workspace_sync WHERE workspace_id = ?`, workspaceID).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return path, err
}

// SyncedWorkspaces lists the workspaces synced with a folder: ID → path.
func (d *DB) SyncedWorkspaces(ctx context.Context) (map[int64]string, error) {
	out := map[int64]string{}
	err := each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		var path string
		if err := r.Scan(&id, &path); err != nil {
			return err
		}
		out[id] = path
		return nil
	}, `SELECT workspace_id, path FROM workspace_sync`)
	return out, err
}

// SetSyncPath links a workspace to a folder ("" unlinks it). The base is
// dropped either way: the next sync starts from what is there.
func (d *DB) SetSyncPath(ctx context.Context, workspaceID int64, path string) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if err := exists(ctx, tx, `SELECT 1 FROM workspace WHERE id = ?`, workspaceID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sync_file WHERE workspace_id = ?`, workspaceID); err != nil {
			return err
		}
		if path == "" {
			_, err := tx.ExecContext(ctx, `DELETE FROM workspace_sync WHERE workspace_id = ?`, workspaceID)
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO workspace_sync (workspace_id, path) VALUES (?, ?)
			 ON CONFLICT (workspace_id) DO UPDATE SET path = excluded.path`, workspaceID, path)
		return err
	})
}

// SyncFiles returns the base of a synced workspace, by path.
func (d *DB) SyncFiles(ctx context.Context, workspaceID int64) (map[string]SyncFile, error) {
	out := map[string]SyncFile{}
	err := each(ctx, d.db, func(r *sql.Rows) error {
		var f SyncFile
		if err := r.Scan(&f.Path, &f.UID, &f.MTime, &f.Size, &f.Hash); err != nil {
			return err
		}
		out[f.Path] = f
		return nil
	}, `SELECT path, uid, mtime, size, hash FROM sync_file WHERE workspace_id = ?`, workspaceID)
	return out, err
}

// UpdateSyncFiles records files as written or read (set) and forgets
// others (gone), in one transaction.
func (d *DB) UpdateSyncFiles(ctx context.Context, workspaceID int64, set []SyncFile, gone []string) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		del, err := tx.PrepareContext(ctx, `DELETE FROM sync_file WHERE workspace_id = ? AND path = ?`)
		if err != nil {
			return err
		}
		defer del.Close()
		for _, p := range gone {
			if _, err := del.ExecContext(ctx, workspaceID, p); err != nil {
				return err
			}
		}
		put, err := tx.PrepareContext(ctx,
			`INSERT INTO sync_file (workspace_id, path, uid, mtime, size, hash) VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT (workspace_id, path) DO UPDATE SET uid = excluded.uid, mtime = excluded.mtime,
			   size = excluded.size, hash = excluded.hash`)
		if err != nil {
			return err
		}
		defer put.Close()
		for _, f := range set {
			if _, err := put.ExecContext(ctx, workspaceID, f.Path, f.UID, f.MTime, f.Size, f.Hash); err != nil {
				return err
			}
		}
		return nil
	})
}

// SyncChanges is what applying a synced folder changed in the database.
type SyncChanges struct {
	// Requests added, updated (content or name), moved, deleted.
	Added, Updated, Moved, Deleted int
	// Folders whose children changed (0: the root): what to refresh.
	Folders []int64
	// Requests whose content changed: open tabs to refresh.
	Requests []int64
}

// ApplySync makes the collection of a workspace what root describes, as
// read from its synced folder: nodes are matched by uid, so a request
// renamed or moved keeps its ID and history. changed are the uids whose
// content (variables, headers, request) is taken from root; the others
// only move or are renamed. What root lacks is deleted.
func (d *DB) ApplySync(ctx context.Context, workspaceID int64, root CollectionFolder, changed map[string]bool) (SyncChanges, error) {
	root, err := checkFolder(root)
	if err != nil {
		return SyncChanges{}, err
	}
	var out SyncChanges
	touched := map[int64]bool{}
	err = d.tx(ctx, func(tx *sql.Tx) error {
		if err := fillUIDs(ctx, tx, workspaceID); err != nil {
			return err
		}
		type node struct {
			id, parent int64
			name       string
			seq        int
		}
		folders := map[string]node{}
		err := eachTx(ctx, tx, func(r *sql.Rows) error {
			var n node
			var parent sql.NullInt64
			var uid string
			if err := r.Scan(&n.id, &parent, &n.name, &n.seq, &uid); err != nil {
				return err
			}
			n.parent = parent.Int64
			folders[uid] = n
			return nil
		}, `SELECT id, parent_id, name, seq, uid FROM folder WHERE workspace_id = ?`, workspaceID)
		if err != nil {
			return err
		}
		requests := map[string]node{}
		err = eachTx(ctx, tx, func(r *sql.Rows) error {
			var n node
			var uid string
			if err := r.Scan(&n.id, &n.parent, &n.name, &n.seq, &uid); err != nil {
				return err
			}
			requests[uid] = n
			return nil
		}, `SELECT r.id, r.folder_id, r.name, r.seq, r.uid FROM request r JOIN folder f ON f.id = r.folder_id
		    WHERE f.workspace_id = ?`, workspaceID)
		if err != nil {
			return err
		}

		w := newTreeWriter(ctx, tx)
		defer w.close()
		if w.err != nil {
			return w.err
		}
		keepFolders, keepRequests := map[string]bool{}, map[string]bool{}
		var walk func(parent int64, f CollectionFolder) error
		walk = func(parent int64, f CollectionFolder) error {
			for i, c := range f.Folders {
				keepFolders[c.UID] = true
				n, ok := folders[c.UID]
				if !ok {
					// A new folder, with everything in it that is new too.
					id, err := w.folder(workspaceID, parent, i, CollectionFolder{UID: c.UID, Name: c.Name, Vars: c.Vars, Headers: c.Headers}, nil)
					if err != nil {
						return err
					}
					touched[parent] = true
					n = node{id: id, parent: parent, name: c.Name, seq: i}
					folders[c.UID] = n
				} else {
					if n.parent != parent || n.seq != i || n.name != c.Name {
						if _, err := tx.ExecContext(ctx, `UPDATE folder SET parent_id = ?, seq = ?, name = ? WHERE id = ?`,
							nullID(parent), i, c.Name, n.id); err != nil {
							return err
						}
						touched[parent], touched[n.parent] = true, true
					}
					if changed[c.UID] {
						if err := saveVars(ctx, tx, "folder_var", "folder_id", n.id, c.Vars); err != nil {
							return err
						}
						if err := saveHeaders(ctx, tx, "folder_header", "folder_id", n.id, c.Headers); err != nil {
							return err
						}
						touched[n.id] = true
					}
				}
				if err := walk(n.id, c); err != nil {
					return err
				}
			}
			for i, q := range f.Requests {
				keepRequests[q.UID] = true
				n, ok := requests[q.UID]
				if !ok {
					if _, err := w.request(parent, i, q); err != nil {
						return err
					}
					touched[parent] = true
					out.Added++
					continue
				}
				if n.parent != parent || n.seq != i {
					if _, err := tx.ExecContext(ctx, `UPDATE request SET folder_id = ?, seq = ? WHERE id = ?`, parent, i, n.id); err != nil {
						return err
					}
					touched[parent], touched[n.parent] = true, true
					if n.parent != parent {
						out.Moved++
					}
				}
				switch {
				case changed[q.UID]:
					if err := replaceRequest(ctx, tx, n.id, q); err != nil {
						return err
					}
					touched[parent] = true
					out.Updated++
					out.Requests = append(out.Requests, n.id)
				case n.name != q.Name:
					if _, err := tx.ExecContext(ctx, `UPDATE request SET name = ? WHERE id = ?`, q.Name, n.id); err != nil {
						return err
					}
					touched[parent] = true
					out.Updated++
					out.Requests = append(out.Requests, n.id)
				}
			}
			return nil
		}
		if err := walk(0, root); err != nil {
			return err
		}
		// Requests first: a request moved out of a deleted folder is kept.
		for uid, n := range requests {
			if !keepRequests[uid] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM request WHERE id = ?`, n.id); err != nil {
					return err
				}
				touched[n.parent] = true
				out.Deleted++
			}
		}
		for uid, n := range folders {
			if !keepFolders[uid] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM folder WHERE id = ?`, n.id); err != nil {
					return err
				}
				touched[n.parent] = true
			}
		}
		return nil
	})
	for id := range touched {
		out.Folders = append(out.Folders, id)
	}
	return out, err
}

// eachTx is each within a transaction.
func eachTx(ctx context.Context, tx *sql.Tx, fn func(*sql.Rows) error, query string, args ...any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ApplyEnvironments makes the environments of a workspace those of a synced
// folder, matched by name: variables replaced, colours set, missing ones
// created, others deleted. A secret keeps its stored value: the folder
// never holds one.
func (d *DB) ApplyEnvironments(ctx context.Context, workspaceID int64, envs []CollectionEnv) error {
	current, err := d.Environments(ctx, workspaceID)
	if err != nil {
		return err
	}
	byName := map[string]Environment{}
	for _, e := range current {
		byName[e.Name] = e
	}
	keep := map[int64]bool{}
	for _, e := range envs {
		id := byName[e.Name].ID
		if id == 0 {
			if id, err = d.CreateEnvironment(ctx, workspaceID, e.Name); err != nil {
				return err
			}
		}
		keep[id] = true
		old := map[string]EnvVar{}
		if list, err := d.EnvVars(ctx, id); err == nil {
			for _, v := range list {
				old[v.Key] = v
			}
		}
		vars := make([]EnvVar, len(e.Vars))
		for i, v := range e.Vars {
			if o, ok := old[v.Key]; ok && v.Secret && v.Value == "" && o.Secret {
				v.Value, v.Locked = o.Value, o.Locked // keeps what is stored
			}
			vars[i] = v
		}
		if err := d.SetEnvVars(ctx, id, vars); err != nil {
			return err
		}
		if byName[e.Name].Color != e.Color {
			if err := d.SetEnvironmentColor(ctx, id, e.Color); err != nil {
				return err
			}
		}
	}
	for _, e := range current {
		if !keep[e.ID] {
			if err := d.DeleteEnvironment(ctx, e.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
