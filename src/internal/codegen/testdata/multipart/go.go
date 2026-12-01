package main

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"time"
)

func main() {
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	w.WriteField("name", "Ada")
	{
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", "form-data; name=\"avatar\"; filename=\"me.png\"")
		h.Set("Content-Type", "image/png")
		part, _ := w.CreatePart(h)
		file, err := os.Open("/home/ada/me.png")
		if err != nil {
			panic(err)
		}
		io.Copy(part, file)
		file.Close()
	}
	w.WriteField("meta", "{\"a\":1}")
	w.Close()
	req, err := http.NewRequest("POST", "https://api.test/upload", &form)
	if err != nil {
		panic(err)
	}
	req.Header["X-Upload"] = []string{"1"}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header["User-Agent"] = []string{""} // no Go-http-client User-Agent
	client := &http.Client{
		Timeout: 60000 * time.Millisecond,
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
