package notefile

import (
	"testing"
)

func rt(t *testing.T, src string) (*File, string) {
	t.Helper()
	f, err := Read([]byte(src), "T", Options{NewID: counterID()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.Write(f.Meta, f.Doc, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != src {
		t.Errorf("unedited rewrite differs:\n got %q\nwant %q", out, src)
	}
	canon, err := Write(f.Meta, f.Doc, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return f, string(canon)
}

func TestCanonicalRoundTrip(t *testing.T) {
	src := "---\nmindmax-id: 3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21\n---\n\n## Next steps\n\n- [ ] Send *the* deck [owner:: Asha] [due:: 2026-12-10]\n- [x] Book\n\n> [!WARNING]\n> The vendor.\n\n> [!DECISION] 2026-12-04\n> Ship.\n> [condition:: QA] [replaces:: Mon]\n\n<details>\n<summary>Background</summary>\n\nMoved.\n\n</details>\n\n---\n\n```go\nx\n```\n\n| a | b \\| c |\n| --- | --- |\n| x<br>y | **z** |\n\nSee [Risks](Risks.md) a\\\nb\n"
	_, canon := rt(t, src)
	if canon != src {
		t.Errorf("canonical differs:\n got %q\nwant %q", canon, src)
	}
}
