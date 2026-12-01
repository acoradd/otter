package main

import (
	"reflect"
	"testing"
)

func TestSearchService(t *testing.T) {
	db := openDB(t)
	quiet := func(string, any) {}
	ws := must(NewWorkspaceService(db, quiet).CreateWorkspace(ctx, "API"))
	tree := NewTreeService(db, quiet)
	users := must(tree.CreateFolder(ctx, ws, 0, "users"))
	admin := must(tree.CreateFolder(ctx, ws, users, "admin"))
	purge := must(tree.CreateRequest(ctx, admin, "Purge users"))

	hits := must(NewSearchService(db).Search(ctx, ws, "purge", "all"))
	want := []SearchHit{{Kind: NodeRequest, ID: purge, Name: "Purge users", Method: "GET", PathIDs: []int64{users, admin}, Path: []string{"users", "admin"}}}
	if !reflect.DeepEqual(hits, want) {
		t.Fatalf("hits = %+v\nwant %+v", hits, want)
	}
	if hits := must(NewSearchService(db).Search(ctx, ws, "", "all")); hits == nil || len(hits) != 0 {
		t.Errorf("empty query: %+v", hits)
	}
}
