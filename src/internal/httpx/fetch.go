package httpx

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
)

// CodeFetchStatus is a document fetch answered with an error status.
const CodeFetchStatus apperr.Code = "FETCH_STATUS" // status

// CodeFetchTooLarge is a document larger than the fetch allows.
const CodeFetchTooLarge apperr.Code = "FETCH_TOO_LARGE"

// maxFetch bounds a fetched document.
const maxFetch = 50 << 20

// Fetch downloads a document (an OpenAPI file) with a workspace's network
// settings: GET, redirects followed, compressed answers decoded.
func Fetch(ctx context.Context, rawURL string, n Network, timeout time.Duration) ([]byte, error) {
	u, err := requestURL(strings.TrimSpace(rawURL), true)
	if err != nil {
		return nil, err
	}
	t, err := NewTransport(n)
	if err != nil {
		return nil, err
	}
	t.DisableCompression = false // Go asks for gzip and decodes it
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, apperr.Wrap(CodeBadURL, err)
	}
	req.Header.Set("Accept", "application/json, application/yaml, text/yaml, */*")
	res, err := (&http.Client{Transport: t}).Do(req)
	if err != nil {
		return nil, sendError(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, apperr.New(CodeFetchStatus).With("status", strconv.Itoa(res.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxFetch+1))
	if err != nil {
		return nil, sendError(ctx, err)
	}
	if len(body) > maxFetch {
		return nil, apperr.New(CodeFetchTooLarge)
	}
	return body, nil
}
