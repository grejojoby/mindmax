package recovery

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequiresSession(t *testing.T) {
	w := httptest.NewRecorder()
	New(nil).ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/recovery/trash", nil))
	if w.Code != 401 {
		t.Fatalf("status %d", w.Code)
	}
}
func TestStrictMutationInput(t *testing.T) {
	valid := `{"mutationId":"11111111-1111-4111-8111-111111111111","expectedRevision":1}`
	for _, tc := range []struct {
		body, action string
		valid        bool
	}{
		{valid, "trash", true}, {valid, "restore-trash", true},
		{strings.TrimSuffix(valid, "}") + `,"revision":2}`, "restore-version", true},
		{valid, "restore-version", false}, {`null`, "trash", false},
		{strings.Replace(valid, `"expectedRevision":1`, `"expectedRevision":0`, 1), "trash", false},
		{strings.Replace(valid, `"expectedRevision":1`, `"expectedRevision":null`, 1), "trash", false},
		{strings.TrimSuffix(valid, "}") + `,"extra":2}`, "trash", false},
		{strings.TrimSuffix(valid, "}") + `,"expectedRevision":2}`, "trash", false},
		{valid + ` {}`, "trash", false},
	} {
		if _, err := parseInput([]byte(tc.body), tc.action); (err == nil) != tc.valid {
			t.Errorf("%s %s: %v", tc.action, tc.body, err)
		}
	}
}
func TestRecoveryHashSeparatesActions(t *testing.T) {
	in := mutationInput{MutationID: "11111111-1111-4111-8111-111111111111", ExpectedRevision: 1}
	if mutationHash("trash", in) == mutationHash("restore-trash", in) {
		t.Fatal("action absent from receipt hash")
	}
}
