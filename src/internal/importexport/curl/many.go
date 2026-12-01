package curl

import "strings"

// Split cuts text into its curl commands: a command starts on a line
// beginning with curl that does not continue the previous one. Lines
// before the first command are dropped.
func Split(text string) []string {
	var out []string
	var cur []string
	continued := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		fields := strings.Fields(trimmed)
		if !continued && len(fields) > 0 && isCurl(fields[0]) {
			if len(cur) > 0 {
				out = append(out, strings.Join(cur, "\n"))
			}
			cur = []string{line}
		} else if len(cur) > 0 {
			cur = append(cur, line)
		}
		end := strings.TrimRight(line, " \t")
		continued = strings.HasSuffix(end, `\`) || strings.HasSuffix(end, "^") || strings.HasSuffix(end, "`") ||
			(continued && end == "") // cmd writes a newline as ^ and an empty line
	}
	if len(cur) > 0 {
		out = append(out, strings.TrimRight(strings.Join(cur, "\n"), "\n"))
	}
	return out
}

// IsCurl tells a text that starts with a curl command.
func IsCurl(text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	return len(fields) > 0 && isCurl(fields[0])
}
