package entitymetrics

import (
	"encoding/json"
	"fmt"
	"net/http"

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

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/entity-metrics", h.getEntityMetrics)
}

func (h *Handler) getEntityMetrics(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	search, err := parseSearchParams(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	summary, err := h.repo.findEntityMetrics(r.Context(), lt, search)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(summary); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func parseSearchParams(r *http.Request) (searchParams, error) {
	q := params.New(r.URL.Query())

	search := searchParams{
		FromUnixNano: q.OptUint("from"),
		ToUnixNano:   q.OptUint("to"),
		CommitHash:   q.String("commit"),
	}

	if err := q.Err(); err != nil {
		return searchParams{}, err
	}

	if search.FromUnixNano != nil && search.ToUnixNano != nil && *search.FromUnixNano > *search.ToUnixNano {
		return searchParams{}, fmt.Errorf(`parameter "from" must not be greater than parameter "to"`)
	}

	return search, nil
}
