package filenames

import (
	"encoding/json"
	"os"
	"testing"
)

type fixtureFile struct {
	Names []struct {
		Title      string `json:"title"`
		Name       string `json:"name"`
		NeedsTitle bool   `json:"needsTitle"`
	} `json:"names"`
	Unique []struct {
		Name     string   `json:"name"`
		Siblings []string `json:"siblings"`
		Want     string   `json:"want"`
	} `json:"unique"`
}

func TestSharedFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixtureFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Names) < 30 {
		t.Fatalf("fixture has %d name cases, want at least 30", len(f.Names))
	}
	for _, c := range f.Names {
		name, needs := Name(c.Title)
		if name != c.Name || needs != c.NeedsTitle {
			t.Errorf("Name(%q) = (%q, %v), want (%q, %v)", c.Title, name, needs, c.Name, c.NeedsTitle)
		}
	}
	for _, c := range f.Unique {
		if got := Unique(c.Name, c.Siblings); got != c.Want {
			t.Errorf("Unique(%q, %q) = %q, want %q", c.Name, c.Siblings, got, c.Want)
		}
	}
}

func TestKeyIgnoresCaseAndNormalisation(t *testing.T) {
	if Key("Plan") != Key("plan") {
		t.Error("Key should ignore case")
	}
	if Key("café") != Key("café") {
		t.Error("Key should ignore NFC/NFD differences")
	}
}
