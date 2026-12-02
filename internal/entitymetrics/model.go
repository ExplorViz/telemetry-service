package entitymetrics

// Names of the metrics that are computed per entity.
const (
	// Number of spans produced by the entity.
	MetricSpanCount = "spanCount"

	// Number of distinct traces that contain at least one span produced by the entity.
	MetricTraceCount = "traceCount"

	// Number of spans produced by the entity whose status is an error.
	MetricErrorSpanCount = "errorSpanCount"

	// Average duration of the spans produced by the entity, in milliseconds.
	// Missing for entities that did not produce any span.
	MetricAverageSpanDuration = "averageSpanDuration"

	// Number of log records emitted by the entity.
	MetricLogCount = "logCount"

	// Number of log records emitted by the entity with a severity of ERROR or higher.
	MetricErrorLogCount = "errorLogCount"

	// Number of distinct metrics (by name and point kind) for which the entity reported data points.
	MetricMetricCount = "metricCount"

	// Number of metric data points reported by the entity.
	MetricMetricDataPointCount = "metricDataPointCount"
)

// countMetrics are the metrics that count telemetry. An entity for which no such telemetry is found has a count of zero.
var countMetrics = []string{
	MetricSpanCount,
	MetricTraceCount,
	MetricErrorSpanCount,
	MetricLogCount,
	MetricErrorLogCount,
	MetricMetricCount,
	MetricMetricDataPointCount,
}

// EntityMetrics contains the metrics that were derived from the telemetry of a single entity.
type EntityMetrics struct {
	// Telemetry lookup key of the entity.
	TelemetryKey string `json:"entityKey"`

	Metrics map[string]float64 `json:"metrics"`
}

// A Summary contains the metrics of every entity of a landscape for which telemetry was found.
type Summary struct {
	Entities []EntityMetrics `json:"entities"`
}
