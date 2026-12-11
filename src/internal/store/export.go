package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/acoradd/otter/src/internal/apperr"
)

// ExportCollection reads a workspace (folderID 0) or a folder with
// everything in it, and the workspace's environments. Secret values are
// left empty unless withSecrets; a secret that cannot be decrypted is
// always empty.
func (d *DB) ExportCollection(ctx context.Context, workspaceID, folderID int64, withSecrets bool) (Collection, error) {
	ws, err := d.Workspace(ctx, workspaceID)
	if err != nil {
		return Collection{}, err
	}
	if folderID != 0 {
		f, err := d.Folder(ctx, folderID)
		if err != nil {
			return Collection{}, err
		}
		if f.WorkspaceID != workspaceID {
			return Collection{}, apperr.New(apperr.NotFound)
		}
	}
	t, err := d.loadTree(ctx, workspaceID)
	if err != nil {
		return Collection{}, err
	}
	c := Collection{Name: ws.Name, Root: t.build(folderID), Environments: []CollectionEnv{}}
	if folderID == 0 {
		c.Root.Name = ws.Name
	} else {
		c.Name = c.Root.Name
	}

	envs, err := d.Environments(ctx, workspaceID)
	if err != nil {
		return Collection{}, err
	}
	for _, e := range envs {
		vars, err := d.EnvVars(ctx, e.ID)
		if err != nil {
			return Collection{}, err
		}
		for i := range vars {
			if vars[i].Secret && !withSecrets {
				vars[i].Value = ""
			}
			vars[i].Locked = false
		}
		c.Environments = append(c.Environments, CollectionEnv{Name: e.Name, Color: e.Color, Vars: vars})
	}
	return c, nil
}

// tree is a whole workspace loaded in a few queries.
type tree struct {
	folders  map[int64]*CollectionFolder
	children map[int64][]int64 // parent ID (0: root) → folder IDs in order
	requests map[int64][]CollectionRequest
}

func (t *tree) build(id int64) CollectionFolder {
	var f CollectionFolder
	if id != 0 {
		f = *t.folders[id]
	}
	f.Folders = []CollectionFolder{}
	for _, c := range t.children[id] {
		f.Folders = append(f.Folders, t.build(c))
	}
	f.Requests = t.requests[id]
	if f.Requests == nil {
		f.Requests = []CollectionRequest{}
	}
	if f.Vars == nil {
		f.Vars = []Var{}
	}
	if f.Headers == nil {
		f.Headers = []Header{}
	}
	return f
}

func (d *DB) loadTree(ctx context.Context, ws int64) (*tree, error) {
	t := &tree{folders: map[int64]*CollectionFolder{}, children: map[int64][]int64{}, requests: map[int64][]CollectionRequest{}}
	err := each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		var parent sql.NullInt64
		var name, uid string
		if err := r.Scan(&id, &parent, &name, &uid); err != nil {
			return err
		}
		t.folders[id] = &CollectionFolder{Name: name, UID: uid}
		t.children[parent.Int64] = append(t.children[parent.Int64], id)
		return nil
	}, `SELECT id, parent_id, name, uid FROM folder WHERE workspace_id = ? ORDER BY seq, id`, ws)
	if err != nil {
		return nil, err
	}
	err = each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		var v Var
		if err := r.Scan(&id, &v.Key, &v.Value, &v.Enabled); err != nil {
			return err
		}
		t.folders[id].Vars = append(t.folders[id].Vars, v)
		return nil
	}, `SELECT x.folder_id, x.key, x.value, x.enabled FROM folder_var x JOIN folder f ON f.id = x.folder_id
	    WHERE f.workspace_id = ? ORDER BY x.seq, x.id`, ws)
	if err != nil {
		return nil, err
	}
	err = each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		var h Header
		var mode string
		if err := r.Scan(&id, &h.Key, &h.Value, &mode, &h.Enabled); err != nil {
			return err
		}
		h.Ignore = mode == "ignore"
		t.folders[id].Headers = append(t.folders[id].Headers, h)
		return nil
	}, `SELECT x.folder_id, x.key, x.value, x.mode, x.enabled FROM folder_header x JOIN folder f ON f.id = x.folder_id
	    WHERE f.workspace_id = ? ORDER BY x.seq, x.id`, ws)
	if err != nil {
		return nil, err
	}

	type place struct {
		folder int64
		index  int
	}
	where := map[int64]place{}
	err = each(ctx, d.db, func(r *sql.Rows) error {
		var id, folder int64
		q := CollectionRequest{}
		e := &q.RequestEdit
		if err := r.Scan(&id, &folder, &q.Name, &e.Method, &e.URL, &e.BodyType, &e.Body, &e.BodyFile, &e.PostScript,
			&e.EncodeURL, &e.FollowRedirects, &e.MaxRedirects, &e.TimeoutMS, paramsColumn{&e.DisabledParams}, &e.PreScript, &q.UID, &e.GraphQLVariables); err != nil {
			return err
		}
		e.Vars, e.Headers, e.BodyFields = []Var{}, []Header{}, []BodyField{}
		where[id] = place{folder, len(t.requests[folder])}
		t.requests[folder] = append(t.requests[folder], q)
		return nil
	}, `SELECT r.id, r.folder_id, r.name, r.method, r.url, r.body_type, r.body, r.body_file, r.post_script,
	    r.encode_url, r.follow_redirects, r.max_redirects, r.timeout_ms, r.disabled_params, r.pre_script, r.uid, r.graphql_variables
	    FROM request r JOIN folder f ON f.id = r.folder_id WHERE f.workspace_id = ? ORDER BY r.seq, r.id`, ws)
	if err != nil {
		return nil, err
	}
	req := func(id int64) *RequestEdit {
		p := where[id]
		return &t.requests[p.folder][p.index].RequestEdit
	}
	err = each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		var v Var
		if err := r.Scan(&id, &v.Key, &v.Value, &v.Enabled); err != nil {
			return err
		}
		e := req(id)
		e.Vars = append(e.Vars, v)
		return nil
	}, `SELECT x.request_id, x.key, x.value, x.enabled FROM request_var x
	    JOIN request r ON r.id = x.request_id JOIN folder f ON f.id = r.folder_id
	    WHERE f.workspace_id = ? ORDER BY x.seq, x.id`, ws)
	if err != nil {
		return nil, err
	}
	err = each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		var h Header
		var mode string
		if err := r.Scan(&id, &h.Key, &h.Value, &mode, &h.Enabled); err != nil {
			return err
		}
		h.Ignore = mode == "ignore"
		e := req(id)
		e.Headers = append(e.Headers, h)
		return nil
	}, `SELECT x.request_id, x.key, x.value, x.mode, x.enabled FROM request_header x
	    JOIN request r ON r.id = x.request_id JOIN folder f ON f.id = r.folder_id
	    WHERE f.workspace_id = ? ORDER BY x.seq, x.id`, ws)
	if err != nil {
		return nil, err
	}
	err = each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		var fl BodyField
		var kind string
		if err := r.Scan(&id, &fl.Key, &kind, &fl.Value, &fl.ContentType, &fl.Enabled); err != nil {
			return err
		}
		fl.File = kind == "file"
		e := req(id)
		e.BodyFields = append(e.BodyFields, fl)
		return nil
	}, `SELECT x.request_id, x.key, x.kind, x.value, x.content_type, x.enabled FROM request_body_field x
	    JOIN request r ON r.id = x.request_id JOIN folder f ON f.id = r.folder_id
	    WHERE f.workspace_id = ? ORDER BY x.seq, x.id`, ws)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// each runs fn on every row of a query.
func each(ctx context.Context, db *sql.DB, fn func(*sql.Rows) error, query string, args ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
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

// ImportSourceOf returns the resynchronizable import that created a folder,
// NOT_FOUND when there is none.
func (d *DB) ImportSourceOf(ctx context.Context, folderID int64) (ImportSource, error) {
	var s ImportSource
	var last sql.NullInt64
	err := d.db.QueryRowContext(ctx,
		`SELECT id, workspace_id, folder_id, kind, url, last_sync_at, last_hash FROM import_source WHERE folder_id = ?
		 ORDER BY id DESC LIMIT 1`, folderID).
		Scan(&s.ID, &s.WorkspaceID, &s.FolderID, &s.Kind, &s.URL, &last, &s.LastHash)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportSource{}, apperr.New(apperr.NotFound)
	}
	s.LastSyncAt = last.Int64
	return s, err
}

// ImportItem is a request created by a resynchronizable import.
type ImportItem struct {
	Key string
	// RequestID is 0 when the request was deleted since.
	RequestID int64
	// Hash is the request as imported; CurrentHash as it is now ("" when
	// deleted). They differ when it was edited locally.
	Hash, CurrentHash string
	Name              string
}

// ImportItems lists the requests an import created.
func (d *DB) ImportItems(ctx context.Context, sourceID int64) ([]ImportItem, error) {
	var items []ImportItem
	err := each(ctx, d.db, func(r *sql.Rows) error {
		var it ImportItem
		var id sql.NullInt64
		if err := r.Scan(&it.Key, &id, &it.Hash); err != nil {
			return err
		}
		it.RequestID = id.Int64
		items = append(items, it)
		return nil
	}, `SELECT key, request_id, hash FROM import_item WHERE source_id = ? ORDER BY id`, sourceID)
	if err != nil {
		return nil, err
	}
	for i, it := range items {
		if it.RequestID == 0 {
			continue
		}
		r, err := d.LoadRequest(ctx, it.RequestID)
		if err != nil {
			return nil, err
		}
		items[i].Name = r.Ref.Name
		items[i].CurrentHash = RequestHash(r.Ref.Name, r.RequestEdit)
	}
	return items, nil
}

// ResyncAdd is a request a resync adds, in the folder at Path under the
// import's folder (created when missing).
type ResyncAdd struct {
	Path    []string
	Request CollectionRequest
}

// ResyncUpdate replaces a request that was not edited locally.
type ResyncUpdate struct {
	RequestID int64
	Request   CollectionRequest
}

// ApplyResync applies a resync in one transaction: added requests,
// updated ones, and the document's new hash and sync time.
func (d *DB) ApplyResync(ctx context.Context, sourceID int64, add []ResyncAdd, update []ResyncUpdate, hash string, now int64) error {
	for i, a := range add {
		e, err := checkRequest(a.Request.RequestEdit)
		if err != nil {
			return err
		}
		add[i].Request.RequestEdit = e
		if add[i].Request.Name, err = cleanName(a.Request.Name); err != nil {
			return err
		}
	}
	for i, u := range update {
		e, err := checkRequest(u.Request.RequestEdit)
		if err != nil {
			return err
		}
		update[i].Request.RequestEdit = e
		if update[i].Request.Name, err = cleanName(u.Request.Name); err != nil {
			return err
		}
	}
	return d.tx(ctx, func(tx *sql.Tx) error {
		var ws, folder int64
		var folderID sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT workspace_id, folder_id FROM import_source WHERE id = ?`, sourceID).
			Scan(&ws, &folderID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return apperr.New(apperr.NotFound)
			}
			return err
		}
		folder = folderID.Int64
		if folder == 0 {
			return apperr.New(apperr.NotFound)
		}
		w := newTreeWriter(ctx, tx)
		defer w.close()
		if w.err != nil {
			return w.err
		}
		item, err := tx.PrepareContext(ctx, `INSERT INTO import_item (source_id, request_id, key, hash) VALUES (?, ?, ?, ?)
		 ON CONFLICT (source_id, key) DO UPDATE SET request_id = excluded.request_id, hash = excluded.hash`)
		if err != nil {
			return err
		}
		defer item.Close()

		for _, a := range add {
			parent := folder
			for _, name := range a.Path {
				id, err := childFolder(ctx, tx, ws, parent, name)
				if err != nil {
					return err
				}
				parent = id
			}
			var seq int
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), -1) + 1 FROM request WHERE folder_id = ?`, parent).Scan(&seq); err != nil {
				return err
			}
			id, err := w.request(parent, seq, a.Request)
			if err != nil {
				return err
			}
			if a.Request.Key == "" {
				continue
			}
			if _, err := item.ExecContext(ctx, sourceID, id, a.Request.Key, RequestHash(a.Request.Name, a.Request.RequestEdit)); err != nil {
				return err
			}
		}
		for _, u := range update {
			if err := replaceRequest(ctx, tx, u.RequestID, u.Request); err != nil {
				return err
			}
			if _, err := item.ExecContext(ctx, sourceID, u.RequestID, u.Request.Key, RequestHash(u.Request.Name, u.Request.RequestEdit)); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE import_source SET last_hash = ?, last_sync_at = ? WHERE id = ?`, hash, now, sourceID)
		return err
	})
}

// SetImportHash records the hash of the document last read and when.
func (d *DB) SetImportHash(ctx context.Context, sourceID int64, hash string, now int64) error {
	return mustAffect(d.db.ExecContext(ctx, `UPDATE import_source SET last_hash = ?, last_sync_at = ? WHERE id = ?`, hash, now, sourceID))
}

// childFolder returns the folder of that name in parent, created at the end
// when missing.
func childFolder(ctx context.Context, tx *sql.Tx, ws, parent int64, name string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM folder WHERE parent_id = ? AND name = ? ORDER BY seq, id LIMIT 1`, parent, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	r, err := tx.ExecContext(ctx,
		`INSERT INTO folder (workspace_id, parent_id, name, seq)
		 VALUES (?, ?, ?, (SELECT COALESCE(MAX(seq), -1) + 1 FROM folder WHERE parent_id = ?))`, ws, parent, name, parent)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// replaceRequest overwrites a checked request, its name included.
func replaceRequest(ctx context.Context, tx *sql.Tx, id int64, q CollectionRequest) error {
	e := q.RequestEdit
	if err := mustAffect(tx.ExecContext(ctx,
		`UPDATE request SET name = ?, method = ?, url = ?, body_type = ?, body = ?, body_file = ?, post_script = ?,
		   encode_url = ?, follow_redirects = ?, max_redirects = ?, timeout_ms = ?, disabled_params = ?, pre_script = ?, graphql_variables = ? WHERE id = ?`,
		q.Name, e.Method, e.URL, e.BodyType, e.Body, e.BodyFile, e.PostScript,
		e.EncodeURL, e.FollowRedirects, e.MaxRedirects, e.TimeoutMS, paramsJSON(e.DisabledParams), e.PreScript, e.GraphQLVariables, id)); err != nil {
		return err
	}
	if err := saveVars(ctx, tx, "request_var", "request_id", id, e.Vars); err != nil {
		return err
	}
	if err := saveHeaders(ctx, tx, "request_header", "request_id", id, e.Headers); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM request_body_field WHERE request_id = ?`, id); err != nil {
		return err
	}
	for i, f := range e.BodyFields {
		kind := "text"
		if f.File {
			kind = "file"
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO request_body_field (request_id, seq, key, kind, value, content_type, enabled) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, i, f.Key, kind, f.Value, f.ContentType, f.Enabled); err != nil {
			return err
		}
	}
	return nil
}

// Subfolders lists a folder and every folder below it.
func (d *DB) Subfolders(ctx context.Context, folderID int64) ([]int64, error) {
	out := []int64{}
	err := each(ctx, d.db, func(r *sql.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		out = append(out, id)
		return nil
	}, `WITH RECURSIVE sub(id) AS (
	      SELECT id FROM folder WHERE id = ?
	      UNION ALL
	      SELECT f.id FROM folder f JOIN sub s ON f.parent_id = s.id
	    ) SELECT id FROM sub`, folderID)
	return out, err
}
