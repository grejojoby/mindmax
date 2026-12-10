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
	MutationID       string        `json:"mutationId"`
	ExpectedRevision int64         `json:"expectedRevision"`
	Revision         int64         `json:"revision,omitempty"`
	AsOf             string        `json:"asOf,omitempty"`
	Block            *blockRestore `json:"block,omitempty"`
}

func validUUID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	_, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	return err == nil
}
func positive(n int64) bool { return n > 0 && n < 9007199254740991 }

var invalidRecovery = errors.New("invalid recovery request")

// Decode objects explicitly to reject duplicate keys and null values.
func inputFields(raw []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, invalidRecovery
	}
	fields := map[string]json.RawMessage{}
	for d.More() {
		key, err := d.Token()
		k, ok := key.(string)
		if err != nil || !ok || fields[k] != nil {
			return nil, invalidRecovery
		}
		var v json.RawMessage
		if d.Decode(&v) != nil || string(v) == "null" {
			return nil, invalidRecovery
		}
		fields[k] = v
	}
	if _, err = d.Token(); err != nil || d.Decode(new(any)) != io.EOF {
		return nil, invalidRecovery
	}
	return fields, nil
}

func parseInput(raw []byte, action string) (mutationInput, error) {
	var in mutationInput
	if len(raw) > 4096 || !utf8.Valid(raw) {
		return in, invalidRecovery
	}
	fields, err := inputFields(raw)
	if err != nil {
		return in, err
	}
	if action == "trash-empty" {
		// {mutationId, asOf}: asOf is the newest deletion time the person saw in the Empty trash preview.
		if len(fields) != 2 || json.Unmarshal(fields["mutationId"], &in.MutationID) != nil || json.Unmarshal(fields["asOf"], &in.AsOf) != nil || !validUUID(in.MutationID) || len(in.AsOf) > 40 {
			return in, invalidRecovery
		}
		if _, err = time.Parse(time.RFC3339Nano, in.AsOf); err != nil {
			return in, invalidRecovery
		}
		in.MutationID = strings.ToLower(in.MutationID)
		return in, nil
	}
	expected := 2
	if action == "restore-version" {
		expected = 3
		if block, ok := fields["block"]; ok {
			expected++
			parts, err := inputFields(block)
			in.Block = new(blockRestore)
			if err != nil || len(parts) != 3 || json.Unmarshal(parts["from"], &in.Block.From) != nil ||
				json.Unmarshal(parts["at"], &in.Block.At) != nil || json.Unmarshal(parts["replace"], &in.Block.Replace) != nil ||
				in.Block.From < 0 || in.Block.At < 0 {
				return in, invalidRecovery
			}
		}
	}
	if len(fields) != expected {
		return in, invalidRecovery
	}
	if json.Unmarshal(fields["mutationId"], &in.MutationID) != nil || json.Unmarshal(fields["expectedRevision"], &in.ExpectedRevision) != nil || !validUUID(in.MutationID) || !positive(in.ExpectedRevision) {
		return in, invalidRecovery
	}
	if action == "restore-version" && (json.Unmarshal(fields["revision"], &in.Revision) != nil || !positive(in.Revision)) {
		return in, invalidRecovery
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
