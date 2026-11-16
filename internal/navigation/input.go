package navigation

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

func validID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	_, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	return err == nil
}

type input struct {
	ExpectedParentID *string
	ParentID         *string
	Favorite         bool
}

func parseInput(raw []byte, action string) (input, error) {
	var in input
	invalid := errors.New("invalid metadata fields")
	if !utf8.Valid(raw) {
		return in, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var fields map[string]json.RawMessage
	if decoder.Decode(&fields) != nil || fields == nil || decoder.Decode(new(any)) != io.EOF {
		return in, invalid
	}
	parent := func(key string) (*string, error) {
		v, ok := fields[key]
		if !ok {
			return nil, invalid
		}
		if string(v) == "null" {
			return nil, nil
		}
		var id string
		if json.Unmarshal(v, &id) != nil || !validID(id) {
			return nil, invalid
		}
		id = strings.ToLower(id)
		return &id, nil
	}
	switch action {
	case "move":
		if len(fields) != 2 {
			return in, invalid
		}
		var err error
		if in.ExpectedParentID, err = parent("expectedParentId"); err != nil {
			return in, err
		}
		if in.ParentID, err = parent("parentId"); err != nil {
			return in, err
		}
	case "favorite":
		v, ok := fields["favorite"]
		if len(fields) != 1 || !ok || string(v) == "null" || json.Unmarshal(v, &in.Favorite) != nil {
			return in, invalid
		}
	case "view":
		if len(fields) != 0 {
			return in, invalid
		}
	default:
		return in, invalid
	}
	return in, nil
}
func sameParent(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
