package importexport

import "github.com/acoradd/otter/src/internal/store"

// ResyncPlan is what a resync changes, computed before anything is written
// (docs/specs/scope-v1.md, section 12).
type ResyncPlan struct {
	Add    []store.ResyncAdd
	Update []store.ResyncUpdate
	// Conflicts changed in the source but were edited locally: left as
	// they are.
	Conflicts []ResyncItem
	// Removed are gone from the source: only listed, never deleted.
	Removed   []ResyncItem
	Unchanged int
}

// ResyncItem is a request a resync reports.
type ResyncItem struct {
	RequestID int64  `json:"requestId"`
	Name      string `json:"name"`
	Key       string `json:"key"`
}

// PlanResync compares the requests an import created with the document
// read again. A request deleted locally stays deleted.
func PlanResync(items []store.ImportItem, fresh store.Collection) ResyncPlan {
	known := map[string]store.ImportItem{}
	for _, it := range items {
		known[it.Key] = it
	}
	var plan ResyncPlan
	seen := map[string]bool{}
	var walk func(f store.CollectionFolder, path []string)
	walk = func(f store.CollectionFolder, path []string) {
		for _, r := range f.Requests {
			if r.Key == "" || seen[r.Key] {
				continue
			}
			seen[r.Key] = true
			it, ok := known[r.Key]
			switch {
			case !ok:
				plan.Add = append(plan.Add, store.ResyncAdd{Path: append([]string{}, path...), Request: r})
			case it.RequestID == 0:
				// deleted locally
			case store.RequestHash(r.Name, r.RequestEdit) == it.Hash:
				plan.Unchanged++
			case it.CurrentHash != it.Hash:
				plan.Conflicts = append(plan.Conflicts, ResyncItem{RequestID: it.RequestID, Name: it.Name, Key: it.Key})
			default:
				plan.Update = append(plan.Update, store.ResyncUpdate{RequestID: it.RequestID, Request: r})
			}
		}
		for _, c := range f.Folders {
			walk(c, append(path, c.Name))
		}
	}
	walk(fresh.Root, nil)
	for _, it := range items {
		if !seen[it.Key] && it.RequestID != 0 {
			plan.Removed = append(plan.Removed, ResyncItem{RequestID: it.RequestID, Name: it.Name, Key: it.Key})
		}
	}
	return plan
}
