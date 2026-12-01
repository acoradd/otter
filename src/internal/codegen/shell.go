package codegen

import (
	"strings"
)

// bashQuote quotes for bash: '…', with ' as '\”.
func bashQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// cmdQuote quotes for Windows cmd the way browsers' "Copy as cURL (cmd)"
// does: ^"…^", cmd's special characters escaped with ^. Inside, the C
// runtime's rule applies: backslashes are literal, unless they come before a
// quote (then doubled, and the quote escaped) or before the closing quote.
func cmdQuote(s string) string {
	var b strings.Builder
	b.WriteString(`^"`)
	backslashes := 0
	for _, c := range s {
		if c == '\\' {
			backslashes++
			continue
		}
		if c == '"' {
			b.WriteString(strings.Repeat(`\`, backslashes*2) + `\^"`)
			backslashes = 0
			continue
		}
		b.WriteString(strings.Repeat(`\`, backslashes))
		backslashes = 0
		switch c {
		case '^', '&', '|', '<', '>', '(', ')', '%', '!', '{', '}', '[', ']':
			b.WriteByte('^')
			b.WriteRune(c)
		case '\r':
		case '\n':
			b.WriteString("^\n\n")
		default:
			b.WriteRune(c)
		}
	}
	b.WriteString(strings.Repeat(`\`, backslashes*2)) // before the closing quote
	b.WriteString(`^"`)
	return b.String()
}

// curlArgs are the arguments of a curl command, each with its value quoted.
func curlArgs(r Request, quote func(string) string) [][]string {
	var args [][]string
	if strings.ContainsAny(r.URL, "{}[]") {
		args = append(args, []string{"--globoff"}) // a {{variable}} is not a curl glob
	}
	if r.Method != "GET" || (r.Method == "GET" && r.hasBody()) {
		args = append(args, []string{"-X", r.Method})
	}
	for _, h := range r.Headers {
		if h.Value == "" {
			args = append(args, []string{"-H", quote(h.Key + ";")})
		} else {
			args = append(args, []string{"-H", quote(h.Key + ": " + h.Value)})
		}
	}
	if _, ok := r.header("Accept-Encoding"); ok {
		args = append(args, []string{"--compressed"}) // curl decodes what it asked for
	}
	switch {
	case r.textBody():
		args = append(args, []string{"--data-raw", quote(r.Body)})
	case r.BodyType == "binary" && r.BodyFile != "":
		args = append(args, []string{"--data-binary", quote("@" + r.BodyFile)})
	case r.BodyType == "multipart":
		for _, f := range r.Fields {
			if f.File {
				spec := f.Key + "=@\"" + f.Value + "\""
				if f.ContentType != "" {
					spec += ";type=" + f.ContentType
				}
				args = append(args, []string{"-F", quote(spec)})
			} else if f.ContentType != "" {
				args = append(args, []string{"-F", quote(f.Key + "=" + f.Value + ";type=" + f.ContentType)})
			} else {
				args = append(args, []string{"--form-string", quote(f.Key + "=" + f.Value)})
			}
		}
	}
	if r.FollowRedirects {
		args = append(args, []string{"-L", "--max-redirs", itoa(r.MaxRedirects)})
	}
	if r.TimeoutMS > 0 {
		args = append(args, []string{"--max-time", seconds(r.TimeoutMS)})
	}
	return args
}

func curlCommand(r Request, quote func(string) string, cont string) string {
	var b strings.Builder
	b.WriteString("curl " + quote(r.URL))
	for _, a := range curlArgs(r, quote) {
		b.WriteString(" " + cont + "\n  " + strings.Join(a, " "))
	}
	b.WriteString("\n")
	return b.String()
}

func curlBash(r Request) string { return curlCommand(r, bashQuote, `\`) }

func curlCmd(r Request) string { return curlCommand(r, cmdQuote, "^") }

// psQuote quotes for PowerShell: '…', with ' as ”.
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// powerShell writes an Invoke-WebRequest call (PowerShell 7).
func powerShell(r Request) string {
	var l []string
	headers := r.otherHeaders("Content-Type")
	if len(headers) > 0 {
		l = append(l, "$headers = @{")
		for _, h := range headers {
			l = append(l, "  "+psQuote(h.Key)+" = "+psQuote(h.Value))
		}
		l = append(l, "}")
	}
	call := []string{"Invoke-WebRequest", "-Uri " + psQuote(r.URL), "-Method " + psQuote(r.Method)}
	if len(headers) > 0 {
		call = append(call, "-Headers $headers", "-SkipHeaderValidation")
	}
	if ct, ok := r.header("Content-Type"); ok {
		call = append(call, "-ContentType "+psQuote(ct))
	}
	switch {
	case r.textBody():
		call = append(call, "-Body "+psQuote(r.Body))
	case r.BodyType == "binary" && r.BodyFile != "":
		call = append(call, "-InFile "+psQuote(r.BodyFile))
	case r.BodyType == "multipart":
		l = append(l, "$form = @{")
		for _, f := range r.Fields {
			if f.File {
				l = append(l, "  "+psQuote(f.Key)+" = Get-Item -LiteralPath "+psQuote(f.Value))
			} else {
				l = append(l, "  "+psQuote(f.Key)+" = "+psQuote(f.Value))
			}
		}
		l = append(l, "}")
		call = append(call, "-Form $form")
	}
	if r.FollowRedirects {
		call = append(call, "-MaximumRedirection "+itoa(r.MaxRedirects))
	} else {
		call = append(call, "-MaximumRedirection 0", "-SkipHttpErrorCheck")
	}
	if r.TimeoutMS > 0 {
		secs := (r.TimeoutMS + 999) / 1000
		call = append(call, "-TimeoutSec "+itoa(secs))
	}
	l = append(l, strings.Join(call, " `\n  "))
	return lines(l...)
}

// rawHTTP writes the request as it goes on the wire.
func rawHTTP(r Request) string {
	target, host := r.URL, ""
	if _, rest, ok := strings.Cut(r.URL, "://"); ok {
		host = rest
		target = "/"
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			host, target = rest[:i], rest[i:]
			if strings.HasPrefix(target, "?") {
				target = "/" + target
			}
		}
		if i := strings.IndexByte(target, '#'); i >= 0 {
			target = target[:i]
		}
	}
	var b strings.Builder
	b.WriteString(r.Method + " " + target + " HTTP/1.1\n")
	if _, ok := r.header("Host"); !ok && host != "" {
		b.WriteString("Host: " + host + "\n")
	}
	const boundary = "----OtterBoundary"
	for _, h := range r.Headers {
		b.WriteString(h.Key + ": " + h.Value + "\n")
	}
	if r.BodyType == "multipart" {
		b.WriteString("Content-Type: multipart/form-data; boundary=" + boundary + "\n")
	}
	b.WriteString("\n")
	switch {
	case r.textBody():
		b.WriteString(r.Body + "\n")
	case r.BodyType == "binary" && r.BodyFile != "":
		b.WriteString("< " + r.BodyFile + "\n")
	case r.BodyType == "multipart":
		for _, f := range r.Fields {
			b.WriteString("--" + boundary + "\n")
			if f.File {
				b.WriteString(`Content-Disposition: form-data; name="` + f.Key + `"; filename="` + baseName(f.Value) + "\"\n")
				b.WriteString("Content-Type: " + fileType(f) + "\n\n< " + f.Value + "\n")
			} else {
				b.WriteString(`Content-Disposition: form-data; name="` + f.Key + "\"\n")
				if f.ContentType != "" {
					b.WriteString("Content-Type: " + f.ContentType + "\n")
				}
				b.WriteString("\n" + f.Value + "\n")
			}
		}
		b.WriteString("--" + boundary + "--\n")
	}
	return b.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	if neg {
		return "-" + string(d)
	}
	return string(d)
}
