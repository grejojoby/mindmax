package notefile

import (
	"bytes"
	"os"
	"testing"
)

func stripIDs(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if a, ok := x["attrs"].(map[string]any); ok {
			delete(a, "id")
			if len(a) == 0 {
				delete(x, "attrs")
			}
		}
		for k, c := range x {
			x[k] = stripIDs(c)
		}
	case []any:
		for i, c := range x {
			x[i] = stripIDs(c)
		}
	}
	return v
}

// TestFixturesStable checks canonical write -> read -> canonical write is a fixed point and
// the document survives, apart from ids.
func TestFixturesStable(t *testing.T) {
	for _, name := range fixtureCases(t) {
		t.Run(name, func(t *testing.T) {
			md, _ := os.ReadFile("testdata/" + name + ".md")
			f, err := Read(md, name, testOpts(t))
			if err != nil || f.ReadOnly {
				t.Skip()
			}
			c1, err := Write(f.Meta, f.Doc, testOpts(t))
			if err != nil {
				t.Fatal(err)
			}
			f2, err := Read(c1, name, testOpts(t))
			if err != nil {
				t.Fatal(err)
			}
			c2, _ := Write(f2.Meta, f2.Doc, testOpts(t))
			if !bytes.Equal(c1, c2) {
				t.Errorf("not stable\n%q\n%q", c1, c2)
			}
			var a, b any
			_ = jsonUnmarshal(f.Doc, &a)
			_ = jsonUnmarshal(f2.Doc, &b)
			if canonJSON(marshal(stripIDs(a))) != canonJSON(marshal(stripIDs(b))) {
				t.Errorf("document changed\n%s\n%s", marshal(stripIDs(a)), marshal(stripIDs(b)))
			}
		})
	}
}
