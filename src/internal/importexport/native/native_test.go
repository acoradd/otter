package native

import (
	"reflect"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/store"
)

func TestRoundTrip(t *testing.T) {
	r := store.CollectionRequest{Name: "Upload", RequestEdit: store.RequestEdit{
		Method: "POST", URL: "{{baseUrl}}/files", BodyType: store.BodyMultipart, PostScript: "bru.setVar('a', 1)",
		EncodeURL: false, FollowRedirects: true, MaxRedirects: 3, TimeoutMS: 5000,
		Vars:           []store.Var{{Key: "id", Value: "1", Enabled: true}},
		Headers:        []store.Header{{Key: "Accept", Ignore: true, Enabled: true}, {Key: "X-A", Value: "b"}},
		BodyFields:     []store.BodyField{{Key: "doc", File: true, Value: "/a.pdf", ContentType: "application/pdf", Enabled: true}},
		DisabledParams: []store.QueryParam{{Key: "v", Value: "2", At: 0}},
	}}
	plain := store.CollectionRequest{Name: "Ping", RequestEdit: store.RequestEdit{
		Method: "GET", URL: "https://x.test", BodyType: store.BodyNone, EncodeURL: true, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000,
		Vars: []store.Var{}, Headers: []store.Header{}, BodyFields: []store.BodyField{},
	}}
	c := store.Collection{
		Name: "Shop",
		Root: store.CollectionFolder{Name: "Shop", Vars: []store.Var{{Key: "v", Value: "1", Enabled: true}}, Headers: []store.Header{},
			Requests: []store.CollectionRequest{},
			Folders: []store.CollectionFolder{{Name: "Files", Vars: []store.Var{}, Headers: []store.Header{{Key: "X", Value: "y", Enabled: true}},
				Folders: []store.CollectionFolder{}, Requests: []store.CollectionRequest{r, plain}}}},
		Environments: []store.CollectionEnv{{Name: "dev", Color: "violet", Vars: []store.EnvVar{{Key: "token", Value: "s", Secret: true, Enabled: true}}}},
	}
	b := Marshal(c)
	if !Is(b) || Is([]byte(`{"info":{}}`)) {
		t.Fatal("not told")
	}
	if strings.Contains(string(b), "timeoutMs\": 30000") || strings.Contains(string(b), "\\u003c") {
		t.Errorf("defaults or escapes written:\n%s", b)
	}
	back, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, c) {
		t.Errorf("round trip:\n got %+v\nwant %+v", back, c)
	}
	_, err = Unmarshal([]byte(`{"otter": 99}`))
	if err == nil {
		t.Error("a newer file is refused")
	}
}
