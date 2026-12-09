package database

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"modernc.org/sqlite"
)

const noteTextLimit = 250000

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("mm_note_text", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case nil:
			return "", nil
		case string:
			return NoteText([]byte(v)), nil
		case []byte:
			return NoteText(v), nil
		default:
			return nil, fmt.Errorf("mm_note_text: unsupported argument %T", v)
		}
	})
	sqlite.MustRegisterScalarFunction("mm_now", 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		return TS(time.Now()), nil
	})
}

// NoteText collects every string value under a key "text" at any depth, in document order, joined by one space and
// cut to 250,000 characters. Invalid JSON yields the empty string.
func NoteText(doc []byte) string {
	dec := json.NewDecoder(strings.NewReader(string(doc)))
	var parts []string
	if !walkText(dec, false, &parts) {
		return ""
	}
	out := strings.Join(parts, " ")
	if r := []rune(out); len(r) > noteTextLimit {
		out = string(r[:noteTextLimit])
	}
	return out
}

// walkText consumes one JSON value; textKey says the value sits under a "text" key.
func walkText(dec *json.Decoder, textKey bool, parts *[]string) bool {
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	switch v := tok.(type) {
	case string:
		if textKey {
			*parts = append(*parts, v)
		}
	case json.Delim:
		switch v {
		case '{':
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return false
				}
				if !walkText(dec, k == "text", parts) {
					return false
				}
			}
		case '[':
			for dec.More() {
				if !walkText(dec, false, parts) {
					return false
				}
			}
		}
		if _, err := dec.Token(); err != nil {
			return false
		}
	}
	return true
}
