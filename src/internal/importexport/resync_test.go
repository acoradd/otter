package importexport

import (
	"reflect"
	"testing"

	"github.com/acoradd/otter/src/internal/store"
)

func TestPlanResync(t *testing.T) {
	r := func(key, url string) store.CollectionRequest {
		return store.CollectionRequest{Name: key, Key: key, RequestEdit: store.RequestEdit{Method: "GET", URL: url, BodyType: store.BodyNone, TimeoutMS: 30000, MaxRedirects: 10}}
	}
	hash := func(q store.CollectionRequest) string { return store.RequestHash(q.Name, q.RequestEdit) }
	same, changed, edited, deleted, gone := r("same", "/a"), r("changed", "/b"), r("edited", "/c"), r("deleted", "/d"), r("gone", "/e")
	items := []store.ImportItem{
		{Key: "same", RequestID: 1, Hash: hash(same), CurrentHash: hash(same), Name: "same"},
		{Key: "changed", RequestID: 2, Hash: hash(changed), CurrentHash: hash(changed), Name: "changed"},
		{Key: "edited", RequestID: 3, Hash: hash(edited), CurrentHash: "local", Name: "edited (mine)"},
		{Key: "deleted", RequestID: 0, Hash: hash(deleted)},
		{Key: "gone", RequestID: 5, Hash: hash(gone), CurrentHash: hash(gone), Name: "gone"},
	}
	newChanged, newEdited, added := r("changed", "/b2"), r("edited", "/c2"), r("added", "/f")
	fresh := store.Collection{Root: store.CollectionFolder{
		Requests: []store.CollectionRequest{same, deleted},
		Folders:  []store.CollectionFolder{{Name: "tag", Requests: []store.CollectionRequest{newChanged, newEdited, added}}},
	}}
	plan := PlanResync(items, fresh)
	want := ResyncPlan{
		Add:       []store.ResyncAdd{{Path: []string{"tag"}, Request: added}},
		Update:    []store.ResyncUpdate{{RequestID: 2, Request: newChanged}},
		Conflicts: []ResyncItem{{RequestID: 3, Name: "edited (mine)", Key: "edited"}},
		Removed:   []ResyncItem{{RequestID: 5, Name: "gone", Key: "gone"}},
		Unchanged: 1,
	}
	if !reflect.DeepEqual(plan, want) {
		t.Errorf("plan:\n got %+v\nwant %+v", plan, want)
	}
}
