package values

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

type pointKind int

const (
	pointKindSum pointKind = iota
	pointKindGauge
	pointKindHistogram
)

// Map the values of the query parameters to the options they select.
var (
	windows = map[string]MetricsWindow{
		"1h":  Window1H,
		"4h":  Window4H,
		"24h": Window24H,
	}

	aggregations = map[string]MetricsAggregation{
		"avg": AggregationAverage,
		"sum": AggregationSum,
		"min": AggregationMinimum,
		"max": AggregationMaximum,
	}

	pointKinds = map[string]pointKind{
		"sum":       pointKindSum,
		"gauge":     pointKindGauge,
		"histogram": pointKindHistogram,
	}
)

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v3/landscapes/{landscapeToken}/metric", h.getMetricValues)
}

func (h *Handler) getMetricValues(w http.ResponseWriter, r *http.Request) {
	lt := r.PathValue("landscapeToken")
	if lt == "" {
		http.Error(w, "Missing or invalid landscape token in path parameter", http.StatusBadRequest)
		return
	}

	q := params.New(r.URL.Query())
	req := MetricValuesRequest{
		Name:         q.String("name"),
		ServiceName:  q.String("service"),
		TelemetryKey: q.String("telemetryKey"),
		Window:       params.EnumOr(q, "window", Window1H, windows),
		Aggregation:  params.Enum(q, "aggregation", aggregations),
	}
	kind := params.Enum(q, "pointKind", pointKinds)

	if err := q.Err(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var vals any
	var err error

	switch kind {
	case pointKindSum:
		vals, err = h.repo.findSumMetricValues(r.Context(), lt, req)
	case pointKindGauge:
		vals, err = h.repo.findGaugeMetricValues(r.Context(), lt, req)
	case pointKindHistogram:
		vals, err = h.repo.findHistogramMetricValue(r.Context(), lt, req)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := json.NewEncoder(w).Encode(vals); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}
