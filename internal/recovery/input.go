package recovery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

type mutationInput struct {
	MutationID       string `json:"mutationId"`
	ExpectedRevision int64  `json:"expectedRevision"`
	Revision         int64  `json:"revision,omitempty"`
	AsOf             string `json:"asOf,omitempty"`
}

func validUUID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	_, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	return err == nil
}
func positive(n int64) bool { return n > 0 && n < 9007199254740991 }
func parseInput(raw []byte, action string) (mutationInput, error) {
	var in mutationInput
	invalid := errors.New("invalid recovery request")
	if len(raw) > 4096 || !utf8.Valid(raw) {
		return in, invalid
	}
	// Decode fields explicitly to reject duplicate keys as well as unknown/null fields.
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return in, invalid
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		key, e := d.Token()
		if e != nil {
			return in, invalid
		}
		k, ok := key.(string)
		if !ok {
			return in, invalid
		}
		if _, ok = fields[k]; ok {
			return in, invalid
		}
		var v json.RawMessage
		if d.Decode(&v) != nil || string(v) == "null" {
			return in, invalid
		}
		fields[k] = v
	}
	if _, err = d.Token(); err != nil || d.Decode(new(any)) != io.EOF {
		return in, invalid
	}
	if action == "trash-empty" {
		// {mutationId, asOf}: asOf is the newest deletion time the person saw in the Empty trash preview.
		if len(fields) != 2 || json.Unmarshal(fields["mutationId"], &in.MutationID) != nil || json.Unmarshal(fields["asOf"], &in.AsOf) != nil || !validUUID(in.MutationID) || len(in.AsOf) > 40 {
			return in, invalid
		}
		if _, err = time.Parse(time.RFC3339Nano, in.AsOf); err != nil {
			return in, invalid
		}
		in.MutationID = strings.ToLower(in.MutationID)
		return in, nil
	}
	expected := 2
	if action == "restore-version" {
		expected = 3
	}
	if len(fields) != expected {
		return in, invalid
	}
	if json.Unmarshal(fields["mutationId"], &in.MutationID) != nil || json.Unmarshal(fields["expectedRevision"], &in.ExpectedRevision) != nil || !validUUID(in.MutationID) || !positive(in.ExpectedRevision) {
		return in, invalid
	}
	if action == "restore-version" && (json.Unmarshal(fields["revision"], &in.Revision) != nil || !positive(in.Revision)) {
		return in, invalid
	}
	in.MutationID = strings.ToLower(in.MutationID)
	return in, nil
}
func mutationHash(action string, in mutationInput) [32]byte {
	raw, _ := json.Marshal(struct {
		Action string        `json:"action"`
		Input  mutationInput `json:"input"`
	}{action, in})
	return sha256.Sum256(raw)
}
