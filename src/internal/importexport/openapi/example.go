package openapi

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"sort"
	"strings"
)

// maxDepth bounds example generation (recursive schemas).
const maxDepth = 8

// example builds an example value from a schema: its example, default or
// first enum value, else a value of its type.
func (p *parser) example(schema map[string]any, depth int, visiting map[string]bool) any {
	if schema == nil || depth > maxDepth {
		return nil
	}
	if name := str(schema["x-otter-ref-name"]); name != "" {
		if visiting[name] {
			return nil
		}
		visiting[name] = true
		defer delete(visiting, name)
	}
	if v, ok := schema["example"]; ok {
		return v
	}
	if ex := list(schema["examples"]); len(ex) > 0 { // 3.1
		return ex[0]
	}
	if v, ok := schema["default"]; ok {
		return v
	}
	if v, ok := schema["const"]; ok {
		return v
	}
	if enum := list(schema["enum"]); len(enum) > 0 {
		return enum[0]
	}
	if all := list(schema["allOf"]); len(all) > 0 {
		merged := map[string]any{}
		for _, s := range all {
			if obj, ok := p.example(p.resolve(s), depth+1, visiting).(map[string]any); ok {
				for k, v := range obj {
					merged[k] = v
				}
			}
		}
		if props := p.properties(schema, visiting); len(props) > 0 {
			for k, v := range p.objectExample(props, depth, visiting) {
				merged[k] = v
			}
		}
		return merged
	}
	for _, k := range []string{"oneOf", "anyOf"} {
		if alts := list(schema[k]); len(alts) > 0 {
			return p.example(p.resolve(alts[0]), depth+1, visiting)
		}
	}
	switch schemaType(schema) {
	case "object":
		return p.objectExample(p.properties(schema, visiting), depth, visiting)
	case "array":
		item := p.example(p.resolve(schema["items"]), depth+1, visiting)
		if item == nil {
			return []any{}
		}
		return []any{item}
	case "integer":
		return 0
	case "number":
		return 0.0
	case "boolean":
		return true
	case "null":
		return nil
	case "string":
		return stringExample(str(schema["format"]))
	}
	return nil
}

func (p *parser) objectExample(props map[string]any, depth int, visiting map[string]bool) map[string]any {
	out := map[string]any{}
	for _, k := range sortedKeys(props) {
		prop := p.resolve(props[k])
		if prop != nil && prop["readOnly"] == true {
			continue // sent by the server only
		}
		out[k] = p.example(prop, depth+1, visiting)
	}
	return out
}

// properties returns the properties of an object schema, allOf parts
// included.
func (p *parser) properties(schema map[string]any, visiting map[string]bool) map[string]any {
	out := map[string]any{}
	for k, v := range m(schema["properties"]) {
		out[k] = v
	}
	for _, s := range list(schema["allOf"]) {
		for k, v := range p.properties(p.resolve(s), visiting) {
			out[k] = v
		}
	}
	return out
}

// schemaType is the type of a schema; with 3.1 type lists, the first that
// is not "null". A schema with properties is an object.
func schemaType(schema map[string]any) string {
	switch t := schema["type"].(type) {
	case string:
		return t
	case []any:
		for _, v := range t {
			if s := str(v); s != "null" {
				return s
			}
		}
		return "null"
	}
	if schema["properties"] != nil {
		return "object"
	}
	if schema["items"] != nil {
		return "array"
	}
	return ""
}

func stringExample(format string) string {
	switch format {
	case "date-time":
		return "2024-01-01T00:00:00Z"
	case "date":
		return "2024-01-01"
	case "time":
		return "00:00:00"
	case "uuid":
		return "00000000-0000-0000-0000-000000000000"
	case "email":
		return "user@example.com"
	case "uri", "url":
		return "https://example.com"
	case "hostname":
		return "example.com"
	case "ipv4":
		return "192.0.2.1"
	case "ipv6":
		return "2001:db8::1"
	case "byte":
		return ""
	}
	return "string"
}

func looksJSON(s string) bool {
	s = strings.TrimSpace(s)
	return (strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")) && json.Valid([]byte(s))
}

func toJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func toJSONCompact(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// toXML writes an example as XML: objects as elements, arrays as repeated
// elements.
func toXML(root string, v any) string {
	var b strings.Builder
	writeXML(&b, root, v, 0)
	return strings.TrimSuffix(b.String(), "\n")
}

func writeXML(b *strings.Builder, name string, v any, depth int) {
	indent := strings.Repeat("  ", depth)
	switch x := v.(type) {
	case map[string]any:
		b.WriteString(indent + "<" + name + ">\n")
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			writeXML(b, k, x[k], depth+1)
		}
		b.WriteString(indent + "</" + name + ">\n")
	case []any:
		for _, item := range x {
			writeXML(b, name, item, depth)
		}
	default:
		var text bytes.Buffer
		_ = xml.EscapeText(&text, []byte(scalar(v)))
		b.WriteString(indent + "<" + name + ">" + text.String() + "</" + name + ">\n")
	}
}
