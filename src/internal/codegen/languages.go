package codegen

import (
	"go/format"
	"strconv"
	"strings"
)

// fetchJS writes a fetch call for Node 20+ (files through openAsBlob).
func fetchJS(r Request) string {
	var l []string
	if r.BodyType == "binary" || r.BodyType == "multipart" {
		l = append(l, "import { openAsBlob } from 'node:fs';", "")
	}
	if r.BodyType == "multipart" {
		l = append(l, "const form = new FormData();")
		for _, f := range r.Fields {
			if f.File {
				l = append(l, "form.append("+jsonString(f.Key)+", await openAsBlob("+jsonString(f.Value)+", { type: "+jsonString(fileType(f))+" }), "+jsonString(baseName(f.Value))+");")
			} else {
				l = append(l, "form.append("+jsonString(f.Key)+", "+jsonString(f.Value)+");")
			}
		}
		l = append(l, "")
	}
	opts := []string{"  method: " + jsonString(r.Method) + ","}
	if len(r.Headers) > 0 {
		opts = append(opts, "  headers: {")
		for _, h := range r.Headers {
			opts = append(opts, "    "+jsonString(h.Key)+": "+jsonString(h.Value)+",")
		}
		opts = append(opts, "  },")
	}
	switch {
	case r.textBody():
		opts = append(opts, "  body: "+jsonString(r.Body)+",")
	case r.BodyType == "binary" && r.BodyFile != "":
		opts = append(opts, "  body: await openAsBlob("+jsonString(r.BodyFile)+"),")
	case r.BodyType == "multipart":
		opts = append(opts, "  body: form,")
	}
	if r.FollowRedirects {
		opts = append(opts, "  redirect: 'follow', // fetch follows up to 20 redirects")
	} else {
		opts = append(opts, "  redirect: 'manual',")
	}
	if r.TimeoutMS > 0 {
		opts = append(opts, "  signal: AbortSignal.timeout("+itoa(r.TimeoutMS)+"),")
	}
	l = append(l, "const response = await fetch("+jsonString(r.URL)+", {")
	l = append(l, opts...)
	l = append(l, "});", "console.log(response.status, await response.text());")
	return lines(l...)
}

// pythonRequests writes a call with the requests library.
func pythonRequests(r Request) string {
	l := []string{"import requests", ""}
	l = append(l, "session = requests.Session()")
	if r.FollowRedirects {
		l = append(l, "session.max_redirects = "+itoa(r.MaxRedirects))
	}
	headers := r.Headers
	if r.BodyType == "multipart" {
		headers = r.otherHeaders("Content-Type")
	}
	args := []string{jsonString(r.Method), jsonString(r.URL)}
	if len(headers) > 0 {
		l = append(l, "headers = {")
		for _, h := range headers {
			l = append(l, "    "+jsonString(h.Key)+": "+jsonString(h.Value)+",")
		}
		l = append(l, "}")
		args = append(args, "headers=headers")
	}
	switch {
	case r.textBody():
		l = append(l, "data = "+jsonString(r.Body)+".encode()")
		args = append(args, "data=data")
	case r.BodyType == "binary" && r.BodyFile != "":
		l = append(l, "data = open("+jsonString(r.BodyFile)+", \"rb\")")
		args = append(args, "data=data")
	case r.BodyType == "multipart":
		l = append(l, "files = [")
		for _, f := range r.Fields {
			if f.File {
				l = append(l, "    ("+jsonString(f.Key)+", ("+jsonString(baseName(f.Value))+", open("+jsonString(f.Value)+", \"rb\"), "+jsonString(fileType(f))+")),")
			} else if f.ContentType != "" {
				l = append(l, "    ("+jsonString(f.Key)+", (None, "+jsonString(f.Value)+", "+jsonString(f.ContentType)+")),")
			} else {
				l = append(l, "    ("+jsonString(f.Key)+", (None, "+jsonString(f.Value)+")),")
			}
		}
		l = append(l, "]")
		args = append(args, "files=files")
	}
	args = append(args, "allow_redirects="+pyBool(r.FollowRedirects))
	if r.TimeoutMS > 0 {
		args = append(args, "timeout="+seconds(r.TimeoutMS))
	}
	l = append(l, "", "response = session.request(", "    "+strings.Join(args, ",\n    ")+",", ")", "print(response.status_code, response.text)")
	return lines(l...)
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// goHTTP writes a program with net/http.
func goHTTP(r Request) string {
	q := strconv.Quote
	imports := []string{`"fmt"`, `"io"`, `"net/http"`}
	var body []string
	bodyVar := "nil"
	switch {
	case r.textBody():
		imports = append(imports, `"strings"`)
		bodyVar = "strings.NewReader(" + q(r.Body) + ")"
	case r.BodyType == "binary" && r.BodyFile != "":
		imports = append(imports, `"os"`)
		body = append(body,
			"\tfile, err := os.Open("+q(r.BodyFile)+")",
			"\tif err != nil {", "\t\tpanic(err)", "\t}", "\tdefer file.Close()")
		bodyVar = "file"
	case r.BodyType == "multipart":
		imports = append(imports, `"bytes"`, `"mime/multipart"`)
		body = append(body, "\tvar form bytes.Buffer", "\tw := multipart.NewWriter(&form)")
		hasFile := false
		for _, f := range r.Fields {
			if f.File {
				hasFile = true
				body = append(body,
					"\t{",
					"\t\th := make(textproto.MIMEHeader)",
					"\t\th.Set(\"Content-Disposition\", "+q(`form-data; name="`+f.Key+`"; filename="`+baseName(f.Value)+`"`)+")",
					"\t\th.Set(\"Content-Type\", "+q(fileType(f))+")",
					"\t\tpart, _ := w.CreatePart(h)",
					"\t\tfile, err := os.Open("+q(f.Value)+")",
					"\t\tif err != nil {", "\t\t\tpanic(err)", "\t\t}",
					"\t\tio.Copy(part, file)",
					"\t\tfile.Close()",
					"\t}")
			} else {
				body = append(body, "\tw.WriteField("+q(f.Key)+", "+q(f.Value)+")")
			}
		}
		if hasFile {
			imports = append(imports, `"net/textproto"`, `"os"`)
		}
		body = append(body, "\tw.Close()")
		bodyVar = "&form"
	}
	if r.TimeoutMS > 0 {
		imports = append(imports, `"time"`)
	}
	sortStrings(imports)

	l := []string{"package main", "", "import ("}
	for _, i := range imports {
		l = append(l, "\t"+i)
	}
	l = append(l, ")", "", "func main() {")
	l = append(l, body...)
	l = append(l, "\treq, err := http.NewRequest("+q(r.Method)+", "+q(r.URL)+", "+bodyVar+")",
		"\tif err != nil {", "\t\tpanic(err)", "\t}")
	for _, h := range r.Headers {
		l = append(l, "\treq.Header["+q(h.Key)+"] = []string{"+q(h.Value)+"}")
	}
	if r.BodyType == "multipart" {
		l = append(l, "\treq.Header.Set(\"Content-Type\", w.FormDataContentType())")
	}
	if _, ok := r.header("User-Agent"); !ok {
		l = append(l, "\treq.Header[\"User-Agent\"] = []string{\"\"} // no Go-http-client User-Agent")
	}
	client := []string{"\tclient := &http.Client{"}
	if r.TimeoutMS > 0 {
		client = append(client, "\t\tTimeout: "+itoa(r.TimeoutMS)+" * time.Millisecond,")
	}
	if r.FollowRedirects {
		client = append(client,
			"\t\tCheckRedirect: func(req *http.Request, via []*http.Request) error {",
			"\t\t\tif len(via) > "+itoa(r.MaxRedirects)+" {",
			"\t\t\t\treturn fmt.Errorf(\"stopped after "+itoa(r.MaxRedirects)+" redirects\")",
			"\t\t\t}",
			"\t\t\treturn nil",
			"\t\t},")
	} else {
		client = append(client,
			"\t\tCheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },")
	}
	client = append(client, "\t\tTransport: &http.Transport{DisableCompression: true},", "\t}")
	l = append(l, client...)
	l = append(l, "\tres, err := client.Do(req)", "\tif err != nil {", "\t\tpanic(err)", "\t}", "\tdefer res.Body.Close()",
		"\tdata, _ := io.ReadAll(res.Body)", "\tfmt.Println(res.Status, string(data))", "}")
	code := lines(l...)
	// Laid out as gofmt would.
	if formatted, err := format.Source([]byte(code)); err == nil {
		return string(formatted)
	}
	return code
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// javaRestricted are headers HttpClient refuses to set.
var javaRestricted = []string{"Host", "Connection", "Content-Length", "Expect", "Upgrade"}

// javaHTTP writes a program with java.net.http.HttpClient (Java 11+).
func javaHTTP(r Request) string {
	l := []string{
		"import java.net.URI;", "import java.net.http.HttpClient;", "import java.net.http.HttpRequest;",
		"import java.net.http.HttpResponse;", "import java.nio.file.Files;", "import java.nio.file.Path;",
		"import java.time.Duration;", "",
		"public class Request {",
		"    public static void main(String[] args) throws Exception {",
	}
	publisher := "HttpRequest.BodyPublishers.noBody()"
	switch {
	case r.textBody():
		publisher = "HttpRequest.BodyPublishers.ofString(" + jsonString(r.Body) + ")"
	case r.BodyType == "binary" && r.BodyFile != "":
		publisher = "HttpRequest.BodyPublishers.ofFile(Path.of(" + jsonString(r.BodyFile) + "))"
	case r.BodyType == "multipart":
		l = append(l,
			"        String boundary = \"----OtterBoundary\";",
			"        var form = new java.io.ByteArrayOutputStream();")
		for _, f := range r.Fields {
			if f.File {
				head := "--\" + boundary + \"\\r\\nContent-Disposition: form-data; name=" + escQ(f.Key) + "; filename=" + escQ(baseName(f.Value)) + "\\r\\nContent-Type: " + fileType(f) + "\\r\\n\\r\\n"
				l = append(l,
					"        form.write((\""+head+"\").getBytes());",
					"        form.write(Files.readAllBytes(Path.of("+jsonString(f.Value)+")));",
					"        form.write(\"\\r\\n\".getBytes());")
			} else {
				ct := ""
				if f.ContentType != "" {
					ct = "\\r\\nContent-Type: " + f.ContentType
				}
				l = append(l, "        form.write((\"--\" + boundary + \"\\r\\nContent-Disposition: form-data; name="+escQ(f.Key)+ct+"\\r\\n\\r\\n\" + "+jsonString(f.Value)+" + \"\\r\\n\").getBytes(\"UTF-8\"));")
			}
		}
		l = append(l, "        form.write((\"--\" + boundary + \"--\\r\\n\").getBytes());", "")
		publisher = "HttpRequest.BodyPublishers.ofByteArray(form.toByteArray())"
	}
	redirect := "HttpClient.Redirect.NEVER"
	if r.FollowRedirects {
		redirect = "HttpClient.Redirect.NORMAL"
		l = append(l, "        // HttpClient follows up to jdk.httpclient.redirects.retrylimit redirects (default 5).")
		l = append(l, "        System.setProperty(\"jdk.httpclient.redirects.retrylimit\", \""+itoa(r.MaxRedirects)+"\");")
	}
	l = append(l,
		"        HttpClient client = HttpClient.newBuilder()",
		"            .followRedirects("+redirect+")",
		"            .build();",
		"        HttpRequest request = HttpRequest.newBuilder()",
		"            .uri(URI.create("+jsonString(r.URL)+"))",
		"            .method("+jsonString(r.Method)+", "+publisher+")")
	if r.TimeoutMS > 0 {
		l = append(l, "            .timeout(Duration.ofMillis("+itoa(r.TimeoutMS)+"))")
	}
	for _, h := range r.otherHeaders(javaRestricted...) {
		l = append(l, "            .header("+jsonString(h.Key)+", "+jsonString(h.Value)+")")
	}
	if r.BodyType == "multipart" {
		l = append(l, "            .header(\"Content-Type\", \"multipart/form-data; boundary=\" + boundary)")
	}
	l = append(l,
		"            .build();",
		"        HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());",
		"        System.out.println(response.statusCode() + \" \" + response.body());",
		"    }",
		"}")
	return lines(l...)
}

// escQ is a quoted parameter inside a Java/C# string literal: \"name\".
func escQ(s string) string {
	inner := jsonString(s)
	return `\"` + inner[1:len(inner)-1] + `\"`
}

// csharpHTTP writes a program with HttpClient (.NET 6+, top-level statements).
func csharpHTTP(r Request) string {
	l := []string{"using System.Net.Http;", "using System.Net.Http.Headers;", ""}
	handler := "var handler = new HttpClientHandler { AllowAutoRedirect = " + strings.ToLower(pyBool(r.FollowRedirects))
	if r.FollowRedirects {
		handler += ", MaxAutomaticRedirections = " + itoa(max(r.MaxRedirects, 1))
	}
	l = append(l, handler+" };", "using var client = new HttpClient(handler);")
	if r.TimeoutMS > 0 {
		l = append(l, "client.Timeout = TimeSpan.FromMilliseconds("+itoa(r.TimeoutMS)+");")
	}
	l = append(l, "", "var request = new HttpRequestMessage(new HttpMethod("+jsonString(r.Method)+"), "+jsonString(r.URL)+");")
	for _, h := range r.otherHeaders("Content-Type") {
		l = append(l, "request.Headers.TryAddWithoutValidation("+jsonString(h.Key)+", "+jsonString(h.Value)+");")
	}
	ct, hasCT := r.header("Content-Type")
	switch {
	case r.textBody():
		l = append(l, "request.Content = new StringContent("+jsonString(r.Body)+");")
	case r.BodyType == "binary" && r.BodyFile != "":
		l = append(l, "request.Content = new StreamContent(File.OpenRead("+jsonString(r.BodyFile)+"));")
	case r.BodyType == "multipart":
		l = append(l, "var form = new MultipartFormDataContent();")
		for _, f := range r.Fields {
			if f.File {
				l = append(l,
					"var file = new StreamContent(File.OpenRead("+jsonString(f.Value)+"));",
					"file.Headers.ContentType = MediaTypeHeaderValue.Parse("+jsonString(fileType(f))+");",
					"form.Add(file, "+jsonString(f.Key)+", "+jsonString(baseName(f.Value))+");")
			} else {
				l = append(l, "form.Add(new StringContent("+jsonString(f.Value)+"), "+jsonString(f.Key)+");")
			}
		}
		l = append(l, "request.Content = form;")
		hasCT = false
	}
	if hasCT && r.hasBody() {
		l = append(l, "request.Content.Headers.Remove(\"Content-Type\");",
			"request.Content.Headers.TryAddWithoutValidation(\"Content-Type\", "+jsonString(ct)+");")
	}
	l = append(l, "", "var response = await client.SendAsync(request);",
		"Console.WriteLine($\"{(int)response.StatusCode} {await response.Content.ReadAsStringAsync()}\");")
	return lines(l...)
}

// phpQuote is a single-quoted PHP string: no $ interpolation.
func phpQuote(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// phpCurl writes a call with PHP's curl extension.
func phpCurl(r Request) string {
	l := []string{"<?php", "", "$ch = curl_init();"}
	opts := []string{
		"    CURLOPT_URL => " + phpQuote(r.URL) + ",",
		"    CURLOPT_CUSTOMREQUEST => " + phpQuote(r.Method) + ",",
		"    CURLOPT_RETURNTRANSFER => true,",
	}
	headers := r.Headers
	if r.BodyType == "multipart" {
		headers = r.otherHeaders("Content-Type")
	}
	if len(headers) > 0 {
		opts = append(opts, "    CURLOPT_HTTPHEADER => [")
		for _, h := range headers {
			opts = append(opts, "        "+phpQuote(h.Key+": "+h.Value)+",")
		}
		opts = append(opts, "    ],")
	}
	if _, ok := r.header("Accept-Encoding"); ok {
		opts = append(opts, "    CURLOPT_ENCODING => '', // decode what was asked for")
	}
	switch {
	case r.textBody():
		opts = append(opts, "    CURLOPT_POSTFIELDS => "+phpQuote(r.Body)+",")
	case r.BodyType == "binary" && r.BodyFile != "":
		opts = append(opts, "    CURLOPT_POSTFIELDS => file_get_contents("+phpQuote(r.BodyFile)+"),")
	case r.BodyType == "multipart":
		opts = append(opts, "    CURLOPT_POSTFIELDS => [")
		for _, f := range r.Fields {
			if f.File {
				opts = append(opts, "        "+phpQuote(f.Key)+" => new CURLFile("+phpQuote(f.Value)+", "+phpQuote(fileType(f))+", "+phpQuote(baseName(f.Value))+"),")
			} else {
				opts = append(opts, "        "+phpQuote(f.Key)+" => "+phpQuote(f.Value)+",")
			}
		}
		opts = append(opts, "    ],")
	}
	opts = append(opts, "    CURLOPT_FOLLOWLOCATION => "+strings.ToLower(pyBool(r.FollowRedirects))+",")
	if r.FollowRedirects {
		opts = append(opts, "    CURLOPT_MAXREDIRS => "+itoa(r.MaxRedirects)+",")
	}
	if r.TimeoutMS > 0 {
		opts = append(opts, "    CURLOPT_TIMEOUT_MS => "+itoa(r.TimeoutMS)+",")
	}
	l = append(l, "curl_setopt_array($ch, [")
	l = append(l, opts...)
	l = append(l, "]);", "", "$body = curl_exec($ch);", "echo curl_getinfo($ch, CURLINFO_RESPONSE_CODE), ' ', $body, PHP_EOL;", "curl_close($ch);")
	return lines(l...)
}
