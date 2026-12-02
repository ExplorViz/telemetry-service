package entitymetrics

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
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

	params, err := parseSearchParams(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	summary, err := h.repo.findEntityMetrics(r.Context(), lt, params)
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
	query := r.URL.Query()

	from, err := parseTimestamp(query.Get("from"), "from")
	if err != nil {
		return searchParams{}, err
	}

	to, err := parseTimestamp(query.Get("to"), "to")
	if err != nil {
		return searchParams{}, err
	}

	if from != nil && to != nil && *from > *to {
		return searchParams{}, fmt.Errorf(`parameter "from" must not be greater than parameter "to"`)
	}

	return searchParams{
		FromUnixNano: from,
		ToUnixNano:   to,
		CommitHash:   query.Get("commit"),
	}, nil
}

// parseTimestamp parses an optional timestamp given in nanoseconds since Unix epoch.
func parseTimestamp(s string, name string) (*uint64, error) {
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil, fmt.Errorf(`invalid value %s for parameter "%s"`, s, name)
	}
	return &v, nil
}
