package trace

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"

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

	query := r.URL.Query()

	limit, err := params.ParseLimit(query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	params := traceSearchParams{
		FromUnixNano: parseUintOrNil(query.Get("from")),
		ToUnixNano:   parseUintOrNil(query.Get("to")),
		ServiceName:  strOrNil(query.Get("serviceName")),
		TelemetryKey: strOrNil(query.Get("telemetryKey")),
		CommitHash:   strOrNil(query.Get("commit")),
		Limit:        limit,
	}

	switch sortBy := query.Get("sortBy"); sortBy {
	case "", "newest":
		params.SortBy = sortNewest
	case "oldest":
		params.SortBy = sortOldest
	case "duration":
		params.SortBy = sortDuration
	default:
		http.Error(w, fmt.Sprintf(`Invalid value %s for parameter "sortBy"`, sortBy), http.StatusBadRequest)
		return
	}

	cursorID := query.Get("cursorId")
	cursorTs := query.Get("cursorTimestamp")
	cursorDuration := query.Get("cursorDuration")

	// The duration of the last seen trace is only needed to continue a search that is sorted by duration.
	needsDuration := params.SortBy == sortDuration

	if cursorID != "" && cursorTs != "" && (cursorDuration != "" || !needsDuration) {
		var parsedTs uint64
		var err error
		if parsedTs, err = strconv.ParseUint(cursorTs, 10, 64); err != nil {
			http.Error(w, "Cursor timestamp is not valid uint64", http.StatusBadRequest)
			return
		}

		var parsedDuration uint64
		if cursorDuration != "" {
			if parsedDuration, err = strconv.ParseUint(cursorDuration, 10, 64); err != nil {
				http.Error(w, "Cursor duration is not valid uint64", http.StatusBadRequest)
				return
			}
		}

		params.Cursor = &traceSearchCursor{
			TraceID:   cursorID,
			Timestamp: parsedTs,
			Duration:  parsedDuration,
		}
	} else if cursorID != "" || cursorTs != "" || cursorDuration != "" {
		http.Error(w, "Provided some, but not all cursor values", http.StatusBadRequest)
		return
	}

	traces, err := h.repo.findLandscapeTraces(r.Context(), lt, params)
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

	query := r.URL.Query()

	limit, err := params.ParseLimit(query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	params := spanSearchParams{
		SearchString:      strOrNil(query.Get("searchString")),
		IncludeAttribKeys: query.Get("includeAttributeKeys") != "",
		IncludeAttribVals: query.Get("includeAttributeValues") != "",
		TelemetryKey:      strOrNil(query.Get("telemetryKey")),
		ServiceName:       strOrNil(query.Get("serviceName")),
		Kind:              strOrNil(query.Get("kind")),
		TraceID:           strOrNil(query.Get("traceId")),
		FromUnixNano:      parseUintOrNil(query.Get("from")),
		ToUnixNano:        parseUintOrNil(query.Get("to")),
		CommitHash:        strOrNil(query.Get("commit")),
		Limit:             limit,
	}

	switch sortBy := query.Get("sortBy"); sortBy {
	case "", "newest":
		params.SortBy = sortNewest
	case "oldest":
		params.SortBy = sortOldest
	case "duration":
		params.SortBy = sortDuration
	default:
		http.Error(w, fmt.Sprintf(`Invalid value %s for parameter "sortBy"`, sortBy), http.StatusBadRequest)
		return
	}

	cursorID := query.Get("cursorId")
	cursorTs := query.Get("cursorTimestamp")
	cursorDuration := query.Get("cursorDuration")

	if cursorID != "" && cursorTs != "" && cursorDuration != "" {
		var err error

		var parsedTs uint64
		if parsedTs, err = strconv.ParseUint(cursorTs, 10, 64); err != nil {
			http.Error(w, "Cursor timestamp is not valid uint64", http.StatusBadRequest)
			return
		}

		var parsedDuration uint64
		if parsedDuration, err = strconv.ParseUint(cursorDuration, 10, 64); err != nil {
			http.Error(w, "Cursor duration is not valid uint64", http.StatusBadRequest)
			return
		}

		params.Cursor = &spanSearchCursor{
			SpanID:    cursorID,
			Timestamp: parsedTs,
			Duration:  parsedDuration,
		}
	} else if cursorID != "" || cursorTs != "" || cursorDuration != "" {
		http.Error(w, "Provided some, but not all cursor values", http.StatusBadRequest)
		return
	}

	spans, err := h.repo.findLandscapeSpans(r.Context(), lt, params)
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

	query := r.URL.Query()

	from, err := strconv.ParseUint(query.Get("from"), 10, 64)
	if err != nil {
		from = 0
	}

	to, err := strconv.ParseUint(query.Get("to"), 10, 64)
	if err != nil {
		to = math.MaxUint64
	}

	commit := query.Get("commit")

	// A limit of zero does not restrict the number of spans.
	var limit uint64
	parsedLimit, err := params.ParseLimit(query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if parsedLimit != nil {
		limit = *parsedLimit
	}

	offset, err := strconv.ParseUint(query.Get("offset"), 10, 64)
	if err != nil {
		offset = 0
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

func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func parseUintOrNil(s string) *uint64 {
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil
	}
	return &v
}
