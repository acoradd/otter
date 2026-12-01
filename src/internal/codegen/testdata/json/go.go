package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func main() {
	req, err := http.NewRequest("POST", "https://api.test/v1/users", strings.NewReader("{\n  \"name\": \"Ada \\\"the\\\" Lovelace\",\n  \"note\": \"it's $HOME & 100% <ok> \\\\ é\"\n}"))
	if err != nil {
		panic(err)
	}
	req.Header["Authorization"] = []string{"Bearer tok'en\"x"}
	req.Header["Accept"] = []string{"*/*"}
	req.Header["Accept-Encoding"] = []string{"gzip, deflate, br"}
	req.Header["Content-Type"] = []string{"application/json"}
	req.Header["User-Agent"] = []string{""} // no Go-http-client User-Agent
	client := &http.Client{
		Timeout: 2500 * time.Millisecond,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return fmt.Errorf("stopped after 5 redirects")
			}
			return nil
		},
		Transport: &http.Transport{DisableCompression: true},
	}
	res, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	fmt.Println(res.Status, string(data))
}
