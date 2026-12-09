package timestamp

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetTimestampsRejectsZeroBucketSize(t *testing.T) {
	mux := http.NewServeMux()
	h := NewHandler(Repository{})
	h.Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/v3/landscapes/token/timestamps?size=0", nil))

	if rec.Code != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
