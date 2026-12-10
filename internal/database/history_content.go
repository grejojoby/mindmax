package database

import (
	"database/sql/driver"
	"encoding/json"

	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("mm_history_content", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		raw := args[0].(string)
		var doc map[string]any
		if json.Unmarshal([]byte(raw), &doc) != nil || doc == nil {
			return raw, nil
		}
		withoutBlockIDs(doc)
		data, err := json.Marshal(doc)
		return string(data), err
	})
}

// Re-reading Markdown generates editor block IDs. Those IDs don't change the
// history when the visible document is the same.
func withoutBlockIDs(node map[string]any) {
	if attrs, ok := node["attrs"].(map[string]any); ok {
		delete(attrs, "id")
		if len(attrs) == 0 {
			delete(node, "attrs")
		}
	}
	for _, field := range []string{"content", "marks"} {
		if items, ok := node[field].([]any); ok && len(items) == 0 {
			delete(node, field)
		}
	}
	if children, ok := node["content"].([]any); ok {
		for _, child := range children {
			if block, ok := child.(map[string]any); ok {
				withoutBlockIDs(block)
			}
		}
	}
}
