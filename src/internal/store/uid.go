package store

import (
	"context"
	"database/sql"

	"github.com/google/uuid"
)

// NewUID is a stable id for a folder or a request of a synced folder: a
// UUID v7, ordered by creation time.
func NewUID() string {
	return uuid.Must(uuid.NewV7()).String()
}

// uidOr is uid, or a new one when it is "".
func uidOr(uid string) string {
	if uid == "" {
		return NewUID()
	}
	return uid
}

// FillUIDs gives a uid to the folders and requests of a workspace that
// have none (made before 1.1, created or copied since).
func (d *DB) FillUIDs(ctx context.Context, workspaceID int64) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		return fillUIDs(ctx, tx, workspaceID)
	})
}

func fillUIDs(ctx context.Context, tx *sql.Tx, ws int64) error {
	for _, q := range []struct{ list, set string }{
		{`SELECT id FROM folder WHERE workspace_id = ? AND uid = ''`, `UPDATE folder SET uid = ? WHERE id = ?`},
		{`SELECT r.id FROM request r JOIN folder f ON f.id = r.folder_id WHERE f.workspace_id = ? AND r.uid = ''`, `UPDATE request SET uid = ? WHERE id = ?`},
	} {
		rows, err := tx.QueryContext(ctx, q.list, ws)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, q.set, NewUID(), id); err != nil {
				return err
			}
		}
	}
	return nil
}

// WithoutUIDs is the folder with every uid cleared: what formats without
// stable ids compare equal to.
func (f CollectionFolder) WithoutUIDs() CollectionFolder {
	f.UID = ""
	if f.Requests != nil {
		reqs := make([]CollectionRequest, len(f.Requests))
		for i, r := range f.Requests {
			r.UID = ""
			reqs[i] = r
		}
		f.Requests = reqs
	}
	if f.Folders != nil {
		folders := make([]CollectionFolder, len(f.Folders))
		for i, c := range f.Folders {
			folders[i] = c.WithoutUIDs()
		}
		f.Folders = folders
	}
	return f
}
