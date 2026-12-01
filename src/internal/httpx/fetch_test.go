package httpx

import (
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/spec", http.StatusFound)
		case "/spec":
			w.Header().Set("Content-Encoding", "gzip")
			gz := gzip.NewWriter(w)
			gz.Write([]byte("openapi: 3.1.0"))
			gz.Close()
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	b, err := Fetch(ctx, srv.URL+"/old", Network{}, 5*time.Second)
	if err != nil || string(b) != "openapi: 3.1.0" {
		t.Errorf("Fetch = %q, %v", b, err)
	}
	_, err = Fetch(ctx, srv.URL+"/missing", Network{}, 5*time.Second)
	wantCode(t, err, CodeFetchStatus)
	_, err = Fetch(ctx, "http://[::1", Network{}, time.Second)
	wantCode(t, err, CodeBadURL)
}
