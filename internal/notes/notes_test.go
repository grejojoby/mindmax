package notes

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRequiresPrincipal(t *testing.T) {
	for _, method := range []string{"GET", "PUT"} {
		w := httptest.NewRecorder()
		New(nil).ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1:9766/api/v1/notes", strings.NewReader(`{}`)))
		if w.Code != 401 {
			t.Fatalf("%s status %d", method, w.Code)
		}
	}
}
