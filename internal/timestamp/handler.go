package timestamp

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/ExplorViz/telemetry-service/internal/params"
)

type Handler struct {
	repo Repository
}

func NewHandler(r Repository) Handler {
	return Handler{
		repo: r,
	}
}

// Size of the buckets into which timestamps are grouped unless the request specifies one.
const defaultBucketSize = 10 * time.Second

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/timestamps", h.getTimestamps)
}

func (h *Handler) getTimestamps(w http.ResponseWriter, r *http.Request) {
	q := params.New(r.URL.Query())

	newest := q.Uint("newest", 0)
	oldest := q.Uint("oldest", 0)
	commit := q.String("commit")

	// The bucket size is given in milliseconds.
	bucketSize := q.Uint("size", uint64(defaultBucketSize.Milliseconds()))

	if err := q.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if bucketSize == 0 {
		http.Error(w, `Parameter "size" must be greater than zero`, http.StatusBadRequest)
		return
	}
	bucketSize *= uint64(time.Millisecond.Nanoseconds())

	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	ts, err := h.repo.findTimestamps(r.Context(), lt, newest, oldest, bucketSize, commit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(ts); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}
