package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
)

// Collection is a tree of folders and requests with the workspace's
// environments: what an import writes and an export reads
// (docs/specs/scope-v1.md, section 12).
type Collection struct {
	Name         string
	Root         CollectionFolder
	Environments []CollectionEnv
}

// CollectionFolder is a folder of a collection with everything in it.
type CollectionFolder struct {
	// UID is the folder's stable id in a synced folder; "" gives a new one.
	UID      string
	Name     string
	Vars     []Var
	Headers  []Header
	Folders  []CollectionFolder
	Requests []CollectionRequest
}

// CollectionRequest is a request of a collection.
type CollectionRequest struct {
	// UID is the request's stable id in a synced folder; "" gives a new one.
	UID  string
	Name string
	// Key identifies the request in its source (an OpenAPI operation), for
	// a resync. Empty when the source cannot be resynchronized.
	Key string
	RequestEdit
}

// CollectionEnv is an environment of a collection. Secret values are in
// clear here: they are encrypted when written.
type CollectionEnv struct {
	Name string
	// Color is "" for the colour the name suggests (Environment.Color).
	Color string
	Vars  []EnvVar
}

// Count returns the number of folders and requests under a folder, itself
// left out.
func (f CollectionFolder) Count() (folders, requests int) {
	requests = len(f.Requests)
	for _, c := range f.Folders {
		fo, re := c.Count()
		folders += 1 + fo
		requests += re
	}
	return folders, requests
}

// ImportTarget is where an import goes.
type ImportTarget struct {
	// WorkspaceID is 0 for a new workspace named after the collection.
	WorkspaceID int64
	// ParentID is the folder the import goes in, 0 for the workspace root.
	ParentID int64
}

// ImportSource is where a resynchronizable import came from.
type ImportSource struct {
	ID          int64
	WorkspaceID int64
	// FolderID is the folder the import created.
	FolderID   int64
	Kind       string
	URL        string
	LastSyncAt int64
	// LastHash is the hash of the document last read.
	LastHash string
}

// ImportResult is what an import created.
type ImportResult struct {
	WorkspaceID int64
	// FolderID is the folder holding the import, 0 when the collection's
	// folders went straight to the root of a new workspace.
	FolderID int64
	// SecretsDropped counts secret values left empty because they could not
	// be encrypted (no keyring).
	SecretsDropped int
}

// ImportCollection writes a collection in one transaction. In a new
// workspace, a collection whose root holds only folders puts them at the
// workspace root (a workspace export comes back as it was); otherwise the
// collection becomes one folder. Environments are added, renamed when the
// workspace already has one of that name. src, when set, records where the
// collection came from and the requests it created, for a resync.
func (d *DB) ImportCollection(ctx context.Context, t ImportTarget, c Collection, src *ImportSource) (ImportResult, error) {
	root, err := checkFolder(c.Root)
	if err != nil {
		return ImportResult{}, err
	}
	if strings.TrimSpace(root.Name) == "" {
		root.Name = c.Name
	}
	var res ImportResult
	err = d.tx(ctx, func(tx *sql.Tx) error {
		w := newTreeWriter(ctx, tx)
		defer w.close()
		if w.err != nil {
			return w.err
		}
		ws := t.WorkspaceID
		if ws == 0 {
			name, err := cleanName(c.Name)
			if err != nil {
				return err
			}
			r, err := tx.ExecContext(ctx, `INSERT INTO workspace (name) VALUES (?)`, name)
			if err != nil {
				return err
			}
			if ws, err = r.LastInsertId(); err != nil {
				return err
			}
			t.ParentID = 0
		} else {
			if err := exists(ctx, tx, `SELECT 1 FROM workspace WHERE id = ?`, ws); err != nil {
				return err
			}
			if err := checkParent(ctx, tx, ws, t.ParentID); err != nil {
				return err
			}
		}
		res.WorkspaceID = ws

		var seq int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(seq), -1) + 1 FROM folder WHERE workspace_id = ? AND parent_id IS ?`,
			ws, nullID(t.ParentID)).Scan(&seq); err != nil {
			return err
		}
		keys := map[string]int64{}
		bare := len(root.Vars) == 0 && len(root.Headers) == 0 && len(root.Requests) == 0
		switch {
		case bare && len(root.Folders) == 0 && src == nil:
			// Environments only: no folder.
		case bare && t.WorkspaceID == 0 && src == nil:
			for i, f := range root.Folders {
				if _, err := w.folder(ws, 0, seq+i, f, keys); err != nil {
					return err
				}
			}
		default:
			if root.Name, err = cleanName(root.Name); err != nil {
				return err
			}
			if res.FolderID, err = w.folder(ws, t.ParentID, seq, root, keys); err != nil {
				return err
			}
		}

		dropped, err := d.importEnvironments(ctx, tx, ws, t.WorkspaceID == 0, c.Environments)
		if err != nil {
			return err
		}
		res.SecretsDropped = dropped

		if src != nil {
			r, err := tx.ExecContext(ctx,
				`INSERT INTO import_source (workspace_id, folder_id, kind, url, last_sync_at, last_hash) VALUES (?, ?, ?, ?, ?, ?)`,
				ws, nullID(res.FolderID), src.Kind, src.URL, src.LastSyncAt, src.LastHash)
			if err != nil {
				return err
			}
			id, _ := r.LastInsertId()
			if err := insertItems(ctx, tx, id, root, keys); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// insertItems records the keyed requests of a collection as imported.
func insertItems(ctx context.Context, tx *sql.Tx, sourceID int64, root CollectionFolder, keys map[string]int64) error {
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO import_item (source_id, request_id, key, hash) VALUES (?, ?, ?, ?)
		 ON CONFLICT (source_id, key) DO UPDATE SET request_id = excluded.request_id, hash = excluded.hash`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	var walk func(f CollectionFolder) error
	walk = func(f CollectionFolder) error {
		for _, r := range f.Requests {
			if r.Key == "" {
				continue
			}
			if _, err := stmt.ExecContext(ctx, sourceID, keys[r.Key], r.Key, RequestHash(r.Name, r.RequestEdit)); err != nil {
				return err
			}
		}
		for _, c := range f.Folders {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

// importEnvironments adds the environments of a collection to a workspace.
// The first becomes the active one in a new workspace.
func (d *DB) importEnvironments(ctx context.Context, tx *sql.Tx, ws int64, activate bool, envs []CollectionEnv) (dropped int, err error) {
	taken := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM environment WHERE workspace_id = ?`, ws)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return 0, err
		}
		taken[strings.ToLower(n)] = true
	}
	rows.Close()
	var seq int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), -1) + 1 FROM environment WHERE workspace_id = ?`, ws).Scan(&seq); err != nil {
		return 0, err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO env_var (environment_id, seq, key, value, secret, enabled) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	for i, e := range envs {
		name, err := cleanName(e.Name)
		if err != nil {
			return 0, err
		}
		name = freeName(name, taken)
		r, err := tx.ExecContext(ctx, `INSERT INTO environment (workspace_id, name, seq, color) VALUES (?, ?, ?, ?)`, ws, name, seq+i, envColor(e.Color))
		if err != nil {
			return 0, err
		}
		env, _ := r.LastInsertId()
		if activate && i == 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE workspace SET active_environment_id = ? WHERE id = ?`, env, ws); err != nil {
				return 0, err
			}
		}
		n := 0
		for _, v := range e.Vars {
			v.Key = strings.TrimSpace(v.Key)
			if v.Key == "" && v.Value == "" {
				continue
			}
			if !varKey.MatchString(v.Key) {
				return 0, apperr.New(CodeInvalidVarKey).With("key", v.Key)
			}
			if v.Secret && v.Value != "" && d.cipher != nil {
				sealed, err := d.cipher.Encrypt(v.Value)
				if err != nil {
					dropped++
					sealed = ""
				}
				v.Value = sealed
			}
			if _, err := stmt.ExecContext(ctx, env, n, v.Key, v.Value, v.Secret, v.Enabled); err != nil {
				return 0, err
			}
			n++
		}
	}
	return dropped, nil
}

// freeName returns name, or "name (2)", "name (3)"… when it is taken, and
// takes it.
func freeName(name string, taken map[string]bool) string {
	out := name
	for i := 2; taken[strings.ToLower(out)]; i++ {
		out = name + " (" + strconv.Itoa(i) + ")"
	}
	taken[strings.ToLower(out)] = true
	return out
}

// checkFolder checks and cleans every request of a folder tree, and every
// variable and header of its folders, before anything is written.
func checkFolder(f CollectionFolder) (CollectionFolder, error) {
	var err error
	if f.Vars, err = cleanVars(f.Vars); err != nil {
		return f, err
	}
	if f.Headers, err = cleanHeaders(f.Headers); err != nil {
		return f, err
	}
	reqs := make([]CollectionRequest, len(f.Requests))
	for i, r := range f.Requests {
		if r.RequestEdit, err = checkRequest(r.RequestEdit); err != nil {
			return f, err
		}
		if r.Name, err = cleanName(r.Name); err != nil {
			return f, err
		}
		reqs[i] = r
	}
	f.Requests = reqs
	folders := make([]CollectionFolder, len(f.Folders))
	for i, c := range f.Folders {
		if c.Name, err = cleanName(c.Name); err != nil {
			return f, err
		}
		if folders[i], err = checkFolder(c); err != nil {
			return f, err
		}
	}
	f.Folders = folders
	return f, nil
}

// treeWriter inserts folders and requests with prepared statements.
type treeWriter struct {
	ctx                                                  context.Context
	err                                                  error
	folderStmt, folderVar, folderHeader                  *sql.Stmt
	requestStmt, requestVar, requestHeader, requestField *sql.Stmt
}

func newTreeWriter(ctx context.Context, tx *sql.Tx) *treeWriter {
	w := &treeWriter{ctx: ctx}
	prep := func(q string) *sql.Stmt {
		if w.err != nil {
			return nil
		}
		s, err := tx.PrepareContext(ctx, q)
		w.err = err
		return s
	}
	w.folderStmt = prep(`INSERT INTO folder (workspace_id, parent_id, name, seq, uid) VALUES (?, ?, ?, ?, ?)`)
	w.folderVar = prep(`INSERT INTO folder_var (folder_id, seq, key, value, enabled) VALUES (?, ?, ?, ?, ?)`)
	w.folderHeader = prep(`INSERT INTO folder_header (folder_id, seq, key, value, mode, enabled) VALUES (?, ?, ?, ?, ?, ?)`)
	w.requestStmt = prep(`INSERT INTO request (folder_id, seq, name, method, url, body_type, body, body_file, post_script,
	  encode_url, follow_redirects, max_redirects, timeout_ms, disabled_params, pre_script, uid, graphql_variables) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	w.requestVar = prep(`INSERT INTO request_var (request_id, seq, key, value, enabled) VALUES (?, ?, ?, ?, ?)`)
	w.requestHeader = prep(`INSERT INTO request_header (request_id, seq, key, value, mode, enabled) VALUES (?, ?, ?, ?, ?, ?)`)
	w.requestField = prep(`INSERT INTO request_body_field (request_id, seq, key, kind, value, content_type, enabled) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	return w
}

func (w *treeWriter) close() {
	for _, s := range []*sql.Stmt{w.folderStmt, w.folderVar, w.folderHeader, w.requestStmt, w.requestVar, w.requestHeader, w.requestField} {
		if s != nil {
			s.Close()
		}
	}
}

// folder inserts a checked folder and everything in it, and returns its ID.
// keys collects the IDs of keyed requests.
func (w *treeWriter) folder(ws, parentID int64, seq int, f CollectionFolder, keys map[string]int64) (int64, error) {
	r, err := w.folderStmt.ExecContext(w.ctx, ws, nullID(parentID), f.Name, seq, uidOr(f.UID))
	if err != nil {
		return 0, err
	}
	id, _ := r.LastInsertId()
	for i, v := range f.Vars {
		if _, err := w.folderVar.ExecContext(w.ctx, id, i, v.Key, v.Value, v.Enabled); err != nil {
			return 0, err
		}
	}
	for i, h := range f.Headers {
		if _, err := w.folderHeader.ExecContext(w.ctx, id, i, h.Key, h.Value, headerMode(h), h.Enabled); err != nil {
			return 0, err
		}
	}
	for i, c := range f.Folders {
		if _, err := w.folder(ws, id, i, c, keys); err != nil {
			return 0, err
		}
	}
	for i, q := range f.Requests {
		rid, err := w.request(id, i, q)
		if err != nil {
			return 0, err
		}
		if q.Key != "" {
			keys[q.Key] = rid
		}
	}
	return id, nil
}

// request inserts a checked request and returns its ID.
func (w *treeWriter) request(folderID int64, seq int, q CollectionRequest) (int64, error) {
	e := q.RequestEdit
	r, err := w.requestStmt.ExecContext(w.ctx, folderID, seq, q.Name, e.Method, e.URL, e.BodyType, e.Body, e.BodyFile, e.PostScript,
		e.EncodeURL, e.FollowRedirects, e.MaxRedirects, e.TimeoutMS, paramsJSON(e.DisabledParams), e.PreScript, uidOr(q.UID), e.GraphQLVariables)
	if err != nil {
		return 0, err
	}
	id, _ := r.LastInsertId()
	for i, v := range e.Vars {
		if _, err := w.requestVar.ExecContext(w.ctx, id, i, v.Key, v.Value, v.Enabled); err != nil {
			return 0, err
		}
	}
	for i, h := range e.Headers {
		if _, err := w.requestHeader.ExecContext(w.ctx, id, i, h.Key, h.Value, headerMode(h), h.Enabled); err != nil {
			return 0, err
		}
	}
	for i, f := range e.BodyFields {
		kind := "text"
		if f.File {
			kind = "file"
		}
		if _, err := w.requestField.ExecContext(w.ctx, id, i, f.Key, kind, f.Value, f.ContentType, f.Enabled); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func headerMode(h Header) string {
	if h.Ignore {
		return "ignore"
	}
	return "set"
}

// RequestHash fingerprints a request as it would be stored: two requests
// with the same hash send the same thing under the same name.
func RequestHash(name string, e RequestEdit) string {
	if c, err := checkRequest(e); err == nil {
		e = c
	}
	if e.Vars == nil {
		e.Vars = []Var{}
	}
	if e.Headers == nil {
		e.Headers = []Header{}
	}
	if e.BodyFields == nil {
		e.BodyFields = []BodyField{}
	}
	b, _ := json.Marshal(struct {
		Name string
		RequestEdit
	}{strings.TrimSpace(name), e})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// envColor keeps an imported colour Otter knows, else the default.
func envColor(c string) string {
	if slices.Contains(EnvColors, c) {
		return c
	}
	return ""
}
