package curl

import (
	"reflect"
	"testing"
)

func TestSplit(t *testing.T) {
	text := "# exported\ncurl https://a.test \\\n  -H 'X: 1'\n\ncurl -X POST https://b.test\ncurl.exe \"https://c.test\" ^\n  -H \"Y: 2\""
	want := []string{"curl https://a.test \\\n  -H 'X: 1'\n", "curl -X POST https://b.test", "curl.exe \"https://c.test\" ^\n  -H \"Y: 2\""}
	if got := Split(text); !reflect.DeepEqual(got, want) {
		t.Errorf("Split =\n%q\nwant\n%q", got, want)
	}
	for _, c := range want {
		if _, err := Parse(c); err != nil {
			t.Errorf("%q: %v", c, err)
		}
	}
	if !IsCurl("  curl x") || IsCurl("openapi: 3") {
		t.Error("IsCurl")
	}
}
