package notefile

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
)

// counterID returns deterministic ids 00000000-0000-4000-8000-000000000001, ...002 and so on.
func counterID() func() string {
	var n atomic.Int64
	return func() string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n.Add(1)) }
}

func pretty(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func compact(raw json.RawMessage) string {
	var sb strings.Builder
	var walk func(n map[string]any, d int)
	walk = func(n map[string]any, d int) {
		sb.WriteString(strings.Repeat(" ", d) + fmt.Sprint(n["type"]))
		if a, ok := n["attrs"].(map[string]any); ok {
			c := map[string]any{}
			for k, v := range a {
				if k != "id" {
					c[k] = v
				}
			}
			if len(c) > 0 {
				b, _ := json.Marshal(c)
				sb.WriteString(" " + string(b))
			}
		}
		if s, ok := n["text"].(string); ok {
			b, _ := json.Marshal(s)
			sb.WriteString(" " + string(b))
		}
		if m, ok := n["marks"].([]any); ok {
			b, _ := json.Marshal(m)
			sb.WriteString(" " + string(b))
		}
		sb.WriteString("\n")
		if cs, ok := n["content"].([]any); ok {
			for _, c := range cs {
				walk(c.(map[string]any), d+1)
			}
		}
	}
	var root map[string]any
	_ = json.Unmarshal(raw, &root)
	walk(root, 0)
	return sb.String()
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
