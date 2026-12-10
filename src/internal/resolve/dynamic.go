package resolve

import (
	"strings"
	"time"
)

// Dynamic variables are values drawn for each send: {{$uuid}},
// {{$timestamp}}… resolve never draws them (it is pure): the send service
// calls Draw and passes the values in Input.Dynamic. Without values (the
// preview), they stay {{$name}} and are marked computed when sending.
//
// A user variable with the same name wins over a dynamic one.

// dynamicNames are the dynamic variables, aliases included (Postman and
// Bruno names, so imported collections work as they are).
var dynamicNames = map[string]bool{
	"$uuid": true, "$guid": true, "$randomUUID": true,
	"$timestamp": true, "$timestampMs": true, "$isoTimestamp": true,
	"$randomInt": true, "$randomAlphanumeric": true, "$randomAlphaNumeric": true,
}

// IsDynamic tells whether a variable name is a dynamic one.
func IsDynamic(name string) bool { return dynamicNames[name] }

// Draw makes a value for every dynamic variable, from a time and a source
// of random bytes (crypto/rand.Read when sending, fixed in tests). Aliases
// share their value: {{$uuid}} and {{$guid}} are the same UUID in a send.
func Draw(now time.Time, random func([]byte) (int, error)) map[string]string {
	b := make([]byte, 16+2+16)
	_, _ = random(b)

	u := b[:16]
	u[6] = u[6]&0x0f | 0x40 // version 4
	u[8] = u[8]&0x3f | 0x80 // RFC 4122 variant
	const hex = "0123456789abcdef"
	var id strings.Builder
	for i, c := range u {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			id.WriteByte('-')
		}
		id.WriteByte(hex[c>>4])
		id.WriteByte(hex[c&15])
	}

	n := int(b[16])<<8 | int(b[17])
	const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	var s strings.Builder
	for _, c := range b[18:] {
		s.WriteByte(alnum[int(c)%len(alnum)])
	}

	utc := now.UTC()
	v := map[string]string{
		"$uuid":               id.String(),
		"$timestamp":          itoa64(utc.Unix()),
		"$timestampMs":        itoa64(utc.UnixMilli()),
		"$isoTimestamp":       utc.Format("2006-01-02T15:04:05.000Z"),
		"$randomInt":          itoa(n % 1001),
		"$randomAlphanumeric": s.String(),
	}
	v["$guid"], v["$randomUUID"] = v["$uuid"], v["$uuid"]
	v["$randomAlphaNumeric"] = v["$randomAlphanumeric"]
	return v
}

func itoa64(n int64) string {
	if n < 0 {
		return "-" + itoa(int(-n))
	}
	return itoa(int(n))
}

// dynamicDefs are the definitions of the dynamic variables a set does not
// define itself: with their drawn value, or computed (kept as written).
func dynamicDefs(defs map[string]*definition, values map[string]string) {
	for name := range dynamicNames {
		if _, ok := defs[name]; ok {
			continue
		}
		d := &definition{source: Source{Kind: SourceDynamic}, shadowed: []Candidate{}}
		if v, ok := values[name]; ok {
			d.raw = v
		} else {
			d.computed = true
		}
		defs[name] = d
	}
}

// exampleDynamic are fixed values of the dynamic variables, to show the
// shape a computed value takes: a UUID, a number, a date.
var exampleDynamic = Draw(time.Unix(0, 0), func(b []byte) (int, error) { clear(b); return len(b), nil })
