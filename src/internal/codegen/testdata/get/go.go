package main

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

func main() {
	req, err := http.NewRequest("GET", "https://api.test/v1/users?page=2&q=a%20b", nil)
	if err != nil {
		panic(err)
	}
	req.Header["Authorization"] = []string{"Bearer tok'en\"x"}
	req.Header["Accept"] = []string{"*/*"}
	req.Header["Accept-Encoding"] = []string{"gzip, deflate, br"}
	req.Header["User-Agent"] = []string{""} // no Go-http-client User-Agent
	client := &http.Client{
		Timeout: 30000 * time.Millisecond,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 10 {
				return fmt.Errorf("stopped after 10 redirects")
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
