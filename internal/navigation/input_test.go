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
