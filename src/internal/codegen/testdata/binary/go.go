package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func main() {
	file, err := os.Open("C:\\data\\export.bin")
	if err != nil {
		panic(err)
	}
	defer file.Close()
	req, err := http.NewRequest("PUT", "https://api.test/files/export.bin", file)
	if err != nil {
		panic(err)
	}
	req.Header["Content-Type"] = []string{"application/octet-stream"}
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
