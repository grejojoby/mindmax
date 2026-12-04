package meetings

import (
	"crypto/sha256"
	"encoding/json"
	"regexp"
	"strings"
)

// D3: a minutes note whose only changes since it was generated are task-item state (checked, owner, due)
// still counts as unedited. noteFingerprint identifies what was generated with that state, the random
// block ids and null attributes normalised away; carryTaskState moves the person's state onto the
// matching items of freshly generated content.

func noteFingerprint(title string, content []byte) []byte {
	var doc any
	if json.Unmarshal(content, &doc) != nil {
		return nil
	}
	// The web editor keeps an empty paragraph after a last block that is not one (TipTap's trailing node), so a
	// minutes note ending in the transcript toggle gains one the first time it is edited there. It is not an edit.
	if d, ok := doc.(map[string]any); ok {
		if c, ok := d["content"].([]any); ok {
			for len(c) > 0 && isEmptyParagraph(c[len(c)-1]) {
				c = c[:len(c)-1]
			}
			d["content"] = c
		}
	}
	b, err := json.Marshal([]any{title, normalizedDoc(doc)})
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(b)
	return sum[:]
}

func isEmptyParagraph(v any) bool {
	n, ok := v.(map[string]any)
	if !ok || n["type"] != "paragraph" {
		return false
	}
	c, _ := n["content"].([]any)
	return len(c) == 0
}

func normalizedDoc(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalizedDoc(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		task := x["type"] == "taskItem"
		for k, e := range x {
			if k != "attrs" {
				out[k] = normalizedDoc(e)
				continue
			}
			attrs, _ := e.(map[string]any)
			kept := map[string]any{}
			for ak, av := range attrs {
				if ak == "id" || av == nil || (task && (ak == "checked" || ak == "owner" || ak == "due")) {
					continue
				}
				kept[ak] = av
			}
			if len(kept) > 0 {
				out["attrs"] = kept
			}
		}
		return out
	}
	return v
}

func taskItems(v any) []map[string]any {
	var out []map[string]any
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = append(out, taskItems(e)...)
		}
	case map[string]any:
		if x["type"] == "taskItem" {
			out = append(out, x)
		}
		if c, ok := x["content"]; ok {
			out = append(out, taskItems(c)...)
		}
	}
	return out
}

func nodeText(v any) string {
	var b strings.Builder
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			b.WriteString(nodeText(e))
		}
	case map[string]any:
		if s, ok := x["text"].(string); ok {
			b.WriteString(s)
		}
		if c, ok := x["content"]; ok {
			b.WriteString(nodeText(c))
		}
	}
	return b.String()
}

func normText(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// The generated text ends "(…; source 00:03, 00:09)" when the item cites transcript lines.
var sourceTail = regexp.MustCompile(`source ([^;()]+)\)$`)

func itemSource(text string) string {
	if m := sourceTail.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// carryTaskState copies checked, owner and due from the task items of current onto the matching items of
// generated. An item matches on the same normalised text or, failing that, on the same cited transcript lines
// when exactly one item on each side cites them. The person's owner and due win over generated ones; an item
// with no match keeps its generated state, and one that is gone from the new minutes is dropped.
func carryTaskState(generated json.RawMessage, current []byte) (json.RawMessage, error) {
	var cur, gen any
	if err := json.Unmarshal(current, &cur); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(generated, &gen); err != nil {
		return nil, err
	}
	type old struct {
		attrs    map[string]any
		key, src string
		used     bool
	}
	var olds []*old
	for _, it := range taskItems(cur) {
		attrs, _ := it["attrs"].(map[string]any)
		text := nodeText(it)
		olds = append(olds, &old{attrs: attrs, key: normText(text), src: itemSource(text)})
	}
	news := taskItems(gen)
	matched := make([]*old, len(news))
	for i, it := range news {
		key := normText(nodeText(it))
		for _, o := range olds {
			if !o.used && o.key == key {
				o.used, matched[i] = true, o
				break
			}
		}
	}
	for i, it := range news {
		src := itemSource(nodeText(it))
		if matched[i] != nil || src == "" {
			continue
		}
		var candidates []*old
		for _, o := range olds {
			if !o.used && o.src == src {
				candidates = append(candidates, o)
			}
		}
		rivals := 0
		for j, other := range news {
			if matched[j] == nil && itemSource(nodeText(other)) == src {
				rivals++
			}
		}
		if len(candidates) == 1 && rivals == 1 {
			candidates[0].used, matched[i] = true, candidates[0]
		}
	}
	for i, o := range matched {
		if o == nil {
			continue
		}
		attrs, _ := news[i]["attrs"].(map[string]any)
		if attrs == nil {
			attrs = map[string]any{}
			news[i]["attrs"] = attrs
		}
		if checked, ok := o.attrs["checked"].(bool); ok {
			attrs["checked"] = checked
		}
		for _, k := range []string{"owner", "due"} {
			if v := o.attrs[k]; v != nil {
				attrs[k] = v
			}
		}
	}
	return json.Marshal(gen)
}
