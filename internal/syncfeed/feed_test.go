package syncfeed

import (
	"net/http/httptest"
	"testing"
)

func TestScopedCursor(t *testing.T) {
	scope := tag("user", "workspace")
	other := tag("different", "workspace")
	for _, n := range []int64{0, 1, 999, 9223372036854775807} {
		v := cursor(scope, n)
		got, err := parseCursor(scope, v)
		if err != nil || got != n {
			t.Fatalf("cursor %q: %d %v", v, got, err)
		}
		if _, err = parseCursor(other, v); err == nil {
			t.Fatal("cross-scope cursor accepted")
		}
	}
	for _, v := range []string{scope + ".-1", scope + ".01", scope + ".+1", scope + ".9223372036854775808", scope + ".1.extra", "bad.3"} {
		if _, err := parseCursor(scope, v); err == nil {
			t.Fatalf("accepted %q", v)
		}
	}
}
func TestFeedRequiresSessionAndGet(t *testing.T) {
	for _, tc := range []struct {
		method string
		want   int
	}{{"GET", 401}, {"POST", 405}} {
		w := httptest.NewRecorder()
		New(nil).ServeHTTP(w, httptest.NewRequest(tc.method, "/api/v1/sync/changes", nil))
		if w.Code != tc.want {
			t.Fatalf("%s: %d", tc.method, w.Code)
		}
	}
}
