package main

import (
	"fmt"
	"io"
	"net/http"
)

func main() {
	req, err := http.NewRequest("DELETE", "{{baseUrl}}/items/{{id}}?tags[]=a", nil)
	if err != nil {
		panic(err)
	}
	req.Header["Authorization"] = []string{"Bearer {{token}}"}
	req.Header["X-Empty"] = []string{""}
	req.Header["User-Agent"] = []string{""} // no Go-http-client User-Agent
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DisableCompression: true},
	}
	res, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	fmt.Println(res.Status, string(data))
}
