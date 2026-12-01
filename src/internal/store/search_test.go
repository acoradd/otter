package store

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
)

// searchFixture: API > customers (Créer un client, List customers) > cards
// (Delete card), API > payments (Refund); another workspace with a match.
func searchFixture(t *testing.T) (treeFixture, map[string]int64) {
	t.Helper()
	f := newTree(t)
	db := f.db
	customers := must(t)(db.CreateFolder(ctx, f.ws, 0, "customers"))
	cards := must(t)(db.CreateFolder(ctx, f.ws, customers, "cards"))
	payments := must(t)(db.CreateFolder(ctx, f.ws, 0, "payments"))
	ids := map[string]int64{"customers": customers, "cards": cards, "payments": payments}
	for _, r := range []struct {
		name, folder, method, url, body string
	}{
		{"Créer un client", "customers", "POST", "https://api.test/v2/customers", `{"email":"ada@example.test"}`},
		{"List customers", "customers", "GET", "https://api.test/v2/customers?expand=cards", ""},
		{"Delete card", "cards", "DELETE", "https://api.test/v2/customers/{{id}}/cards/{{cardId}}", ""},
		{"Refund", "payments", "POST", "https://api.test/v1/refunds", `{"reason":"duplicate"}`},
	} {
		id := must(t)(db.CreateRequest(ctx, ids[r.folder], r.name))
		e := validEdit()
		e.Method, e.URL, e.BodyType, e.Body, e.BodyFields = r.method, r.url, "json", r.body, nil
		if err := db.SaveRequest(ctx, id, e); err != nil {
			t.Fatal(err)
		}
		ids[r.name] = id
	}
	elsewhere := must(t)(db.CreateRequest(ctx, f.foreign, "List customers elsewhere"))
	ids["elsewhere"] = elsewhere
	return f, ids
}

func names(hits []Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, string(h.Kind[0])+":"+h.Name)
	}
	return out
}

func TestSearch(t *testing.T) {
	f, ids := searchFixture(t)
	tests := []struct {
		query string
		want  []string
	}{
		{"creer", []string{"r:Créer un client"}},                                                    // accents ignored
		{"CLIENT", []string{"r:Créer un client"}},                                                   // case ignored
		{"cust", []string{"f:customers", "r:List customers", "r:Delete card", "r:Créer un client"}}, // prefix; the name matches first
		{"list cust", []string{"r:List customers"}},                                                 // every word
		{"ada@example", []string{"r:Créer un client"}},                                              // body words
		{"/v1/ref", []string{"r:Refund"}},                                                           // substring of a URL
		{"stomers?exp", []string{"r:List customers"}},                                               // substring inside a word
		{"{{cardId}}", []string{"r:Delete card"}},                                                   // placeholders
		{"card", []string{"f:cards", "r:Delete card", "r:List customers"}},
		{"pay", []string{"f:payments"}},
		{"zz", nil},
		{"  ", nil},
		{`"quoted" OR x*`, nil}, // FTS syntax is just text
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			hits, err := f.db.Search(ctx, f.ws, tt.query, ScopeAll)
			if err != nil {
				t.Fatal(err)
			}
			if got := names(hits); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Search(%q) = %v, want %v", tt.query, got, tt.want)
			}
		})
	}

	hits, _ := f.db.Search(ctx, f.ws, "delete card", ScopeAll)
	want := Hit{
		Kind: KindRequest, ID: ids["Delete card"], Name: "Delete card", Method: "DELETE",
		URL:     "https://api.test/v2/customers/{{id}}/cards/{{cardId}}",
		PathIDs: []int64{ids["customers"], ids["cards"]}, Path: []string{"customers", "cards"},
	}
	if len(hits) != 1 || !reflect.DeepEqual(hits[0], want) {
		t.Errorf("hit = %+v\nwant %+v", hits, want)
	}
	folderHits, _ := f.db.Search(ctx, f.ws, "cards", ScopeAll)
	if folderHits[0].Kind != KindFolder || !reflect.DeepEqual(folderHits[0].PathIDs, []int64{ids["customers"], ids["cards"]}) {
		t.Errorf("folder hit = %+v", folderHits[0])
	}
	// A folder counts the requests under it, subfolders included.
	if hits, _ := f.db.Search(ctx, f.ws, "customers", ScopeFolders); len(hits) != 1 || hits[0].Requests != 3 {
		t.Errorf("customers = %+v", hits)
	}
}

func TestSearchScopes(t *testing.T) {
	f, _ := searchFixture(t)
	tests := []struct {
		query string
		scope Scope
		want  []string
	}{
		{"cust", ScopeName, []string{"r:List customers"}},
		{"cust", ScopeURL, []string{"r:List customers", "r:Delete card", "r:Créer un client"}},
		{"cust", ScopeFolders, []string{"f:customers"}},
		{"cust", ScopeBody, nil},
		{"ada", ScopeBody, []string{"r:Créer un client"}},
		{"ada", ScopeName, nil},
		{"/v1/ref", ScopeURL, []string{"r:Refund"}},
		{"/v1/ref", ScopeName, nil},
		{"und", ScopeName, []string{"r:Refund"}}, // substring of a name
	}
	for _, tt := range tests {
		hits, err := f.db.Search(ctx, f.ws, tt.query, tt.scope)
		if err != nil {
			t.Fatal(err)
		}
		if got := names(hits); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Search(%q, %s) = %v, want %v", tt.query, tt.scope, got, tt.want)
		}
	}
	_, err := f.db.Search(ctx, f.ws, "x", "everything")
	wantCode(t, err, apperr.InvalidInput)
}

func TestSearchFolderNamesWithWildcards(t *testing.T) {
	f := newTree(t)
	must(t)(f.db.CreateFolder(ctx, f.ws, 0, "100% done"))
	must(t)(f.db.CreateFolder(ctx, f.ws, 0, "under_score"))
	for q, want := range map[string]int{"%": 1, "_": 1, "0% d": 1, "x_y": 0} {
		hits, err := f.db.Search(ctx, f.ws, q, ScopeAll)
		if err != nil || len(hits) != want {
			t.Errorf("Search(%q) = %v, %v: want %d", q, names(hits), err, want)
		}
	}
}

func TestSearchLimit(t *testing.T) {
	f := newTree(t)
	folder := must(t)(f.db.CreateFolder(ctx, f.ws, 0, "many"))
	for i := 0; i < SearchLimit+20; i++ {
		must(t)(f.db.CreateRequest(ctx, folder, fmt.Sprintf("order %d", i)))
	}
	if hits, _ := f.db.Search(ctx, f.ws, "order", ScopeAll); len(hits) != SearchLimit {
		t.Errorf("%d hits, want %d", len(hits), SearchLimit)
	}
}

// TestSearchStaysFast checks the spec's target: under 50 ms on 10 000 requests.
func TestSearchStaysFast(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 10 000 requests")
	}
	db := open(t)
	ws, err := db.SeedDemo(ctx, "Large", LargeDemo)
	if err != nil {
		t.Fatal(err)
	}
	queries := []string{"item", "GET item 42", "resources-41", "/items/9999", "Folder 1.2.3", "delete", "zzz", "v1"}
	start := time.Now()
	const rounds = 5
	for i := 0; i < rounds; i++ {
		for _, q := range queries {
			if _, err := db.Search(ctx, ws, q, ScopeAll); err != nil {
				t.Fatal(err)
			}
		}
	}
	per := time.Since(start) / (rounds * time.Duration(len(queries)))
	t.Logf("Search: %s per query on %d requests", per, LargeDemo.Requests)
	if per > 50*time.Millisecond {
		t.Errorf("a search takes %s, want under 50ms", per)
	}
}
