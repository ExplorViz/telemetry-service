package trace

import (
	"encoding/json"
	"fmt"
	"math"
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
var sortings = map[string]searchSorting{
	"newest":   sortNewest,
	"oldest":   sortOldest,
	"duration": sortDuration,
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/traces", h.getLandscapeTraces)
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/spans", h.getLandscapeSpans)
	mux.HandleFunc("POST /v3/landscapes/{landscapeToken}/communication/spans", h.getCommunicationSpans)
	mux.HandleFunc("DELETE /v3/landscapes/{landscapeToken}/trace-data", h.deleteTraceData)
}

func (h *Handler) getLandscapeTraces(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	q := params.New(r.URL.Query())
	search := traceSearchParams{
		FromUnixNano: q.OptUint("from"),
		ToUnixNano:   q.OptUint("to"),
		ServiceName:  q.OptString("serviceName"),
		TelemetryKey: q.OptString("telemetryKey"),
		CommitHash:   q.OptString("commit"),
		Limit:        q.OptUint("limit"),
		SortBy:       params.EnumOr(q, "sortBy", sortNewest, sortings),
	}

	// The duration of the last seen trace is only needed to continue a search that is sorted by duration.
	cursorParams := []string{"cursorId", "cursorTimestamp"}
	if search.SortBy == sortDuration {
		cursorParams = append(cursorParams, "cursorDuration")
	}

	if q.AllOrNone(cursorParams...) {
		search.Cursor = &traceSearchCursor{
			TraceID:   q.String("cursorId"),
			Timestamp: q.Uint("cursorTimestamp", 0),
			Duration:  q.Uint("cursorDuration", 0),
		}
	}

	if err := q.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	traces, err := h.repo.findLandscapeTraces(r.Context(), lt, search)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(traces); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func (h *Handler) getLandscapeSpans(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	q := params.New(r.URL.Query())
	search := spanSearchParams{
		SearchString:      q.OptString("searchString"),
		IncludeAttribKeys: q.Bool("includeAttributeKeys"),
		IncludeAttribVals: q.Bool("includeAttributeValues"),
		TelemetryKey:      q.OptString("telemetryKey"),
		ServiceName:       q.OptString("serviceName"),
		Kind:              q.OptString("kind"),
		TraceID:           q.OptString("traceId"),
		FromUnixNano:      q.OptUint("from"),
		ToUnixNano:        q.OptUint("to"),
		CommitHash:        q.OptString("commit"),
		Limit:             q.OptUint("limit"),
		SortBy:            params.EnumOr(q, "sortBy", sortNewest, sortings),
	}

	if q.AllOrNone("cursorId", "cursorTimestamp", "cursorDuration") {
		search.Cursor = &spanSearchCursor{
			SpanID:    q.String("cursorId"),
			Timestamp: q.Uint("cursorTimestamp", 0),
			Duration:  q.Uint("cursorDuration", 0),
		}
	}

	if err := q.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	spans, err := h.repo.findLandscapeSpans(r.Context(), lt, search)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(spans); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func (h *Handler) getCommunicationSpans(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	q := params.New(r.URL.Query())

	from := q.Uint("from", 0)
	to := q.Uint("to", math.MaxUint64)
	commit := q.String("commit")

	// A limit of zero does not restrict the number of spans.
	limit := q.Uint("limit", 0)
	offset := q.Uint("offset", 0)

	if err := q.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var sreqs []commSpansRequest
	if err := json.NewDecoder(r.Body).Decode(&sreqs); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	for _, sreq := range sreqs {
		if sreq.SourceTelemetryKey == "" || sreq.TargetTelemetryKey == "" {
			http.Error(w, "A request object is missing source or target visualization object ID", http.StatusBadRequest)
			return
		}
	}

	var cs CommSpans
	if len(sreqs) == 0 {
		cs = CommSpans{
			Spans: map[string]Span{},
			Pairs: []SpanPair{},
		}
	} else {
		var err error
		if cs, err = h.repo.findCommunicationSpans(r.Context(), lt, sreqs, from, to, commit, limit, offset); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	if err := json.NewEncoder(w).Encode(cs); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func (h *Handler) deleteTraceData(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	if err := h.repo.deleteAll(r.Context(), lt); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(fmt.Sprintf("Trace data successfully deleted for landscape %s", lt)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}
