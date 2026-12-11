package store

import (
	"context"
	"testing"
)

func TestBodyTypeConstraintWidened(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	res, err := db.ImportCollection(ctx, ImportTarget{}, sample(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := db.db.QueryRow(`SELECT r.id FROM request r JOIN folder f ON f.id = r.folder_id WHERE f.workspace_id = ? LIMIT 1`, res.WorkspaceID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`UPDATE request SET body_type = 'graphql' WHERE id = ?`, id); err != nil {
		t.Errorf("graphql is a body type: %v", err)
	}
	if _, err := db.db.Exec(`UPDATE request SET body_type = 'soap' WHERE id = ?`, id); err == nil {
		t.Errorf("the constraint still refuses other types")
	}
	var check string
	if err := db.db.QueryRow(`PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		t.Errorf("integrity_check = %q, %v", check, err)
	}
}
