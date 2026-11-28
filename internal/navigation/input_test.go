package navigation

import "testing"

func TestMetadataValidation(t *testing.T) {
	for _, tc := range []struct {
		body   string
		action string
		ok     bool
	}{
		{`{"expectedParentId":null,"parentId":null}`, "move", true},
		{`{"expectedParentId":null,"parentId":"11111111-1111-4111-8111-111111111111"}`, "move", true},
		{`{"parentId":null}`, "move", false}, {`{"expectedParentId":null,"parentId":false}`, "move", false},
		{`{"favorite":true}`, "favorite", true}, {`{"favorite":null}`, "favorite", false}, {`{}`, "favorite", false},
		{`{"favorite":false,"extra":1}`, "favorite", false}, {`{}`, "view", true}, {`null`, "view", false},
	} {
		if _, err := parseInput([]byte(tc.body), tc.action); (err == nil) != tc.ok {
			t.Errorf("%s %s: %v", tc.action, tc.body, err)
		}
	}
}

func TestIconValidation(t *testing.T) {
	for _, ok := range []string{`{"icon":"📓"}`, `{"icon":"👩‍👩‍👧‍👦"}`, `{"icon":"1️⃣"}`, `{"icon":null}`, `{"icon":"★"}`} {
		if _, err := parseInput([]byte(ok), "icon"); err != nil {
			t.Errorf("%s rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{`{"icon":""}`, `{"icon":" "}`, `{"icon":"a b"}`, `{"icon":"\n"}`, `{"icon":"abcdefghijklmnopq"}`, `{"icon":1}`, `{}`, `{"icon":"📓","favorite":true}`} {
		if _, err := parseInput([]byte(bad), "icon"); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	in, _ := parseInput([]byte(`{"icon":null}`), "icon")
	if in.Icon != nil {
		t.Fatal("null must clear the icon")
	}
}
