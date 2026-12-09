package catalog

import (
	"encoding/json"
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

// Maps the values of the "sortBy" parameter to the orderings they select.
var sortings = map[string]MetricsSorting{
	"nameAsc":  SortNameAsc,
	"nameDesc": SortNameDesc,
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/metrics", h.getLandscapeMetrics)
}

func (h *Handler) getLandscapeMetrics(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	q := params.New(r.URL.Query())
	search := MetricsSearchParams{
		SearchString:           q.OptString("searchString"),
		IncludeDescription:     q.Bool("includeDescription"),
		IncludeAttributeKeys:   q.Bool("includeAttributeKeys"),
		IncludeAttributeValues: q.Bool("includeAttributeValues"),
		PointKind:              q.OptString("pointKind"),
		ServiceName:            q.OptString("serviceName"),
		TelemetryKey:           q.OptString("telemetryKey"),
		Limit:                  q.OptUint("limit"),
		SortBy:                 params.EnumOr(q, "sortBy", SortNameAsc, sortings),
	}

	if q.AllOrNone("cursorName", "cursorPointKind") {
		search.Cursor = &MetricsSearchCursor{
			Name:      q.String("cursorName"),
			PointKind: q.String("cursorPointKind"),
		}
	}

	if err := q.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	metrics, err := h.repo.findMetricsCatalog(r.Context(), lt, search)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(metrics); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}
