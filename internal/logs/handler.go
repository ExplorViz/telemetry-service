package logs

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
var sortings = map[string]LogSearchSorting{
	"newest":   SortNewest,
	"oldest":   SortOldest,
	"severity": SortHighestSeverity,
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/logs", h.getLandscapeLogs)
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/log-levels", h.getLandscapeLogLevels)
}

func (h *Handler) getLandscapeLogs(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	q := params.New(r.URL.Query())
	search := LogSearchParams{
		MessageBody:       q.OptString("messageBody"),
		IncludeAttribKeys: q.Bool("includeAttributeKeys"),
		IncludeAttribVals: q.Bool("includeAttributeValues"),
		ServiceName:       q.OptString("serviceName"),
		TelemetryKey:      q.OptString("telemetryKey"),
		MinSeverity:       q.OptUint("minSeverity"),
		MaxSeverity:       q.OptUint("maxSeverity"),
		SeverityText:      q.OptString("severityText"),
		TraceID:           q.OptString("traceId"),
		SpanID:            q.OptString("spanId"),
		FromUnixNano:      q.OptUint("from"),
		ToUnixNano:        q.OptUint("to"),
		CommitHash:        q.OptString("commit"),
		SortBy:            params.EnumOr(q, "sortBy", SortNewest, sortings),
	}

	// A limit of zero does not restrict the number of logs.
	limit := q.Uint("limit", 0)

	if q.AllOrNone("cursorId", "cursorTimestamp", "cursorSeverity") {
		search.Cursor = &LogSearchCursor{
			LogID:          q.String("cursorId"),
			Timestamp:      q.Uint("cursorTimestamp", 0),
			SeverityNumber: q.Uint("cursorSeverity", 0),
		}
	}

	if err := q.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	logs, err := h.repo.findLogs(r.Context(), lt, search, limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(logs); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func (h *Handler) getLandscapeLogLevels(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	levels, err := h.repo.findLogLevels(r.Context(), lt)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(levels); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}
