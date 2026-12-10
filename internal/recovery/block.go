package recovery

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/grejojoby/mindmax/internal/notes"
)

type blockRestore struct {
	From    int  `json:"from"`
	At      int  `json:"at"`
	Replace bool `json:"replace"`
}

func restoreBlock(current, earlier notes.Note, target blockRestore) (notes.Note, error) {
	type document struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}
	var before, after document
	invalid := errors.New("invalid block restore")
	if json.Unmarshal(earlier.Content, &before) != nil || json.Unmarshal(current.Content, &after) != nil {
		return notes.Note{}, invalid
	}
	from, at := target.From, target.At
	if from < 0 || from >= len(before.Content) || at < 0 || at > len(after.Content) || (target.Replace && at == len(after.Content)) {
		return notes.Note{}, invalid
	}
	if target.Replace {
		after.Content[at] = before.Content[from]
	} else {
		after.Content = slices.Insert(after.Content, at, before.Content[from])
	}
	content, err := json.Marshal(after)
	if err != nil || len(content) > notes.MaxContentBytes {
		return notes.Note{}, invalid
	}
	schema, err := notes.ValidateDocument(content)
	if err != nil {
		return notes.Note{}, invalid
	}
	current.SchemaVersion, current.Content = schema, content
	return current, nil
}
