package store

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/acoradd/otter/src/internal/apperr"
)

// SearchLimit is the most hits a search returns.
const SearchLimit = 50

// Hit is a request or a folder found by a search.
type Hit struct {
	Kind NodeKind
	ID   int64
	Name string
	// Method and URL of a request.
	Method string
	URL    string
	// PathIDs and Path are the folders from the root down to the request's
	// folder, or down to the folder itself.
	PathIDs []int64
	Path    []string
	// Requests is the number of requests under a folder, subfolders included.
	Requests int
}

// Scope is what a search looks in.
type Scope string

const (
	ScopeAll     Scope = "all"     // requests by name, URL and body, and folders
	ScopeName    Scope = "name"    // request names
	ScopeURL     Scope = "url"     // request URLs
	ScopeBody    Scope = "body"    // request bodies
	ScopeFolders Scope = "folders" // folder names
)

// Search finds requests and folders of a workspace (docs/specs, section 9):
// requests by words in their name, URL and body, accents ignored, each word
// a prefix ("cust" finds "customers"); then by substring of their name or
// URL (from 3 characters: "/v2/us"); folders by part of their name. Word
// matches come first, best first.
//
// A scope other than ScopeAll looks in one place only.
func (d *DB) Search(ctx context.Context, workspaceID int64, query string, scope Scope) ([]Hit, error) {
	// The FTS columns each scope looks in: words, then substrings.
	words, substrings := map[Scope]string{
		ScopeAll: "", ScopeName: "{name}", ScopeURL: "{url}", ScopeBody: "{body}", ScopeFolders: "-",
	}[scope], map[Scope]string{
		ScopeAll: "", ScopeName: "{name}", ScopeURL: "{url}", ScopeBody: "-", ScopeFolders: "-",
	}[scope]
	if words == "" && scope != ScopeAll {
		return nil, apperr.New(apperr.InvalidInput).With("scope", string(scope))
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return []Hit{}, nil
	}
	filter := func(cols, match string) string {
		if cols == "" {
			return match
		}
		return cols + " : (" + match + ")"
	}
	hits := []Hit{}
	seen := map[int64]bool{}
	add := func(rows []Hit) {
		for _, h := range rows {
			if len(hits) < SearchLimit && !seen[h.ID] {
				seen[h.ID] = true
				hits = append(hits, h)
			}
		}
	}

	if w := wordQuery(query); w != "" && words != "-" {
		rows, err := d.searchRequests(ctx, `request_fts`, filter(words, w), workspaceID, `bm25(request_fts, 10.0, 5.0, 1.0)`)
		if err != nil {
			return nil, err
		}
		add(rows)
	}
	if utf8.RuneCountInString(query) >= 3 && len(hits) < SearchLimit && substrings != "-" {
		rows, err := d.searchRequests(ctx, `request_fts_tri`, filter(substrings, phrase(query)), workspaceID, `bm25(request_fts_tri)`)
		if err != nil {
			return nil, err
		}
		add(rows)
	}

	folders := []Hit{}
	if scope == ScopeAll || scope == ScopeFolders {
		var err error
		if folders, err = d.searchFolders(ctx, workspaceID, query); err != nil {
			return nil, err
		}
	}
	hits = append(folders, hits...)
	if len(hits) > SearchLimit {
		hits = hits[:SearchLimit]
	}
	return hits, d.addPaths(ctx, workspaceID, hits)
}

// searchRequests runs one FTS query. table and rank are constants.
func (d *DB) searchRequests(ctx context.Context, table, match string, workspaceID int64, rank string) ([]Hit, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT r.id, r.name, r.method, r.url, r.folder_id
		 FROM `+table+` JOIN request r ON r.id = `+table+`.rowid JOIN folder f ON f.id = r.folder_id
		 WHERE `+table+` MATCH ? AND f.workspace_id = ?
		 ORDER BY `+rank+`, r.id LIMIT ?`, match, workspaceID, SearchLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []Hit
	for rows.Next() {
		h := Hit{Kind: KindRequest}
		var folder int64
		if err := rows.Scan(&h.ID, &h.Name, &h.Method, &h.URL, &folder); err != nil {
			return nil, err
		}
		h.PathIDs = []int64{folder} // completed by addPaths
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

func (d *DB) searchFolders(ctx context.Context, workspaceID int64, query string) ([]Hit, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT id, name FROM folder WHERE workspace_id = ? AND name LIKE ? ESCAPE '\' ORDER BY length(name), name LIMIT 10`,
		workspaceID, "%"+likeEscape(query)+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := []Hit{}
	for rows.Next() {
		h := Hit{Kind: KindFolder}
		if err := rows.Scan(&h.ID, &h.Name); err != nil {
			return nil, err
		}
		h.PathIDs = []int64{h.ID}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// addPaths turns the folder each hit holds in PathIDs into its full path.
func (d *DB) addPaths(ctx context.Context, workspaceID int64, hits []Hit) error {
	if len(hits) == 0 {
		return nil
	}
	rows, err := d.db.QueryContext(ctx, `SELECT id, COALESCE(parent_id, 0), name FROM folder WHERE workspace_id = ?`, workspaceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type folder struct {
		parent int64
		name   string
	}
	all := map[int64]folder{}
	for rows.Next() {
		var id int64
		var f folder
		if err := rows.Scan(&id, &f.parent, &f.name); err != nil {
			return err
		}
		all[id] = f
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Requests under each folder hit, subfolders included.
	var counts map[int64]int
	for _, h := range hits {
		if h.Kind == KindFolder && counts == nil {
			if counts, err = d.requestsPerFolder(ctx, workspaceID); err != nil {
				return err
			}
		}
	}
	for i := range hits {
		if hits[i].Kind == KindFolder {
			for id, n := range counts {
				for cur, steps := id, 0; cur != 0 && steps <= len(all); steps++ {
					if cur == hits[i].ID {
						hits[i].Requests += n
						break
					}
					cur = all[cur].parent
				}
			}
		}
		var ids []int64
		var names []string
		for cur, n := hits[i].PathIDs[0], 0; cur != 0 && n <= len(all); n++ {
			f := all[cur]
			ids = append([]int64{cur}, ids...)
			names = append([]string{f.name}, names...)
			cur = f.parent
		}
		hits[i].PathIDs, hits[i].Path = ids, names
	}
	return nil
}

// wordQuery makes an FTS5 query of the words of a search: each one a
// quoted prefix ("cust"*), all required. Punctuation splits words, as the
// unicode61 tokenizer does.
func wordQuery(q string) string {
	var terms []string
	for _, w := range strings.FieldsFunc(q, func(r rune) bool {
		return !(r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127)
	}) {
		terms = append(terms, phrase(w)+"*")
	}
	return strings.Join(terms, " ")
}

// phrase quotes text for FTS5: one phrase, quotes doubled.
func phrase(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// requestsPerFolder counts the requests directly in each folder of a workspace.
func (d *DB) requestsPerFolder(ctx context.Context, workspaceID int64) (map[int64]int, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT r.folder_id, COUNT(*) FROM request r JOIN folder f ON f.id = r.folder_id
		 WHERE f.workspace_id = ? GROUP BY r.folder_id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
