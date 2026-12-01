package main

import (
	"context"

	"github.com/acoradd/otter/src/internal/store"
)

// SearchHit is a result of the search box.
type SearchHit struct {
	Kind   NodeKind `json:"kind"`
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Method string   `json:"method"`
	URL    string   `json:"url"`
	// PathIDs and Path are the folders from the root down to the request's
	// folder, or to the folder itself: the tree opens them to show the hit.
	PathIDs []int64  `json:"pathIds"`
	Path    []string `json:"path"`
	// Requests is the number of requests under a folder, subfolders included.
	Requests int `json:"requests"`
}

// SearchService finds requests and folders.
type SearchService struct {
	db *store.DB
}

func NewSearchService(db *store.DB) *SearchService { return &SearchService{db: db} }

// Search finds requests and folders of a workspace: words of names, URLs
// and bodies (accents ignored), substrings of names and URLs, folder names.
// scope is "all", or "name", "url", "body", "folders" to look there only.
func (s *SearchService) Search(ctx context.Context, workspaceID int64, query, scope string) ([]SearchHit, error) {
	hits, err := s.db.Search(ctx, workspaceID, query, store.Scope(scope))
	if err != nil {
		return nil, err
	}
	out := make([]SearchHit, len(hits))
	for i, h := range hits {
		out[i] = SearchHit{Kind: NodeKind(h.Kind), ID: h.ID, Name: h.Name, Method: h.Method, URL: h.URL, PathIDs: h.PathIDs, Path: h.Path, Requests: h.Requests}
		if out[i].PathIDs == nil {
			out[i].PathIDs, out[i].Path = []int64{}, []string{}
		}
	}
	return out, nil
}
