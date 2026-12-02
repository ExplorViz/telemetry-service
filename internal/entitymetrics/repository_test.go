package entitymetrics

import (
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestMergeRowsCombinesSignalsPerEntity(t *testing.T) {
	entities := mergeRows(
		[]spanMetricsRow{{TelemetryKey: "b", SpanCount: 4, TraceCount: 2, ErrorSpanCount: 1, AverageSpanDuration: 1.5}},
		[]logMetricsRow{{TelemetryKey: "b", LogCount: 7, ErrorLogCount: 3}, {TelemetryKey: "a", LogCount: 1}},
		[]metricMetricsRow{{TelemetryKey: "b", MetricCount: 2, MetricDataPointCount: 20}},
	)

	want := []EntityMetrics{
		{TelemetryKey: "a", Metrics: map[string]float64{
			MetricSpanCount: 0, MetricTraceCount: 0, MetricErrorSpanCount: 0,
			MetricLogCount: 1, MetricErrorLogCount: 0,
			MetricMetricCount: 0, MetricMetricDataPointCount: 0,
		}},
		{TelemetryKey: "b", Metrics: map[string]float64{
			MetricSpanCount: 4, MetricTraceCount: 2, MetricErrorSpanCount: 1, MetricAverageSpanDuration: 1.5,
			MetricLogCount: 7, MetricErrorLogCount: 3,
			MetricMetricCount: 2, MetricMetricDataPointCount: 20,
		}},
	}

	if !reflect.DeepEqual(entities, want) {
		t.Errorf("got %v, want %v", entities, want)
	}
}

func TestMergeRowsWithoutTelemetryIsEmptyList(t *testing.T) {
	if entities := mergeRows(nil, nil, nil); entities == nil || len(entities) != 0 {
		t.Errorf("got %v, want empty non-nil list", entities)
	}
}

func TestParseSearchParams(t *testing.T) {
	params, err := parseSearchParams(httptest.NewRequest("GET", "/?from=10&to=20&commit=abc", nil))
	if err != nil {
		t.Fatal(err)
	}
	if *params.FromUnixNano != 10 || *params.ToUnixNano != 20 || params.CommitHash != "abc" {
		t.Errorf("unexpected params %+v", params)
	}

	params, err = parseSearchParams(httptest.NewRequest("GET", "/", nil))
	if err != nil || params.FromUnixNano != nil || params.ToUnixNano != nil {
		t.Errorf("time range should be optional, got %+v, %v", params, err)
	}

	for _, query := range []string{"from=abc", "to=-1", "from=20&to=10"} {
		if _, err := parseSearchParams(httptest.NewRequest("GET", "/?"+query, nil)); err == nil {
			t.Errorf("expected error for query %q", query)
		}
	}
}

func TestBuildConditions(t *testing.T) {
	from, to := uint64(10), uint64(20)
	conditions, queryParams := buildConditions("token", searchParams{FromUnixNano: &from, ToUnixNano: &to, CommitHash: "abc"}, "CommitHash")

	want := "ExplorvizTokenId = @landscapeToken AND ExplorvizTelemetryKey != ''" +
		" AND Timestamp_ns >= @from AND Timestamp_ns < @to AND CommitHash = @commit"
	if conditions != want {
		t.Errorf("got %q, want %q", conditions, want)
	}
	if len(queryParams) != 4 {
		t.Errorf("got %d query params, want 4", len(queryParams))
	}

	conditions, queryParams = buildConditions("token", searchParams{}, "CommitHash")
	if conditions != "ExplorvizTokenId = @landscapeToken AND ExplorvizTelemetryKey != ''" || len(queryParams) != 1 {
		t.Errorf("unexpected unrestricted conditions %q with %d params", conditions, len(queryParams))
	}
}
