package trace

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetLandscapeTracesRejectsIncompleteCursor(t *testing.T) {
	mux := http.NewServeMux()
	h := NewHandler(Repository{})
	h.Register(mux)

	for _, query := range []string{
		"cursorId=abc",
		"cursorTimestamp=10",
		"sortBy=duration&cursorId=abc&cursorTimestamp=10",
		"sortBy=duration&cursorId=abc&cursorTimestamp=10&cursorDuration=x",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/v3/landscapes/token/traces?"+query, nil))

		if rec.Code != http.StatusBadRequest {
			t.Errorf("query %q: got status %d, want %d", query, rec.Code, http.StatusBadRequest)
		}
	}
}
