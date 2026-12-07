package timestamp

// A Timestamp represents a time interval in which communication between visualization entities occurs.
type Timestamp struct {
	// Starting point of a time range within which some number of spans started,
	// as Unix Epoch nanosecond timestamp (inclusive).
	FromUnixNano int64 `json:"fromUnixNano,string"`

	// End point of a time range within which some number of spans started,
	// as Unix Epoch nanosecond timestamp (exclusive).
	ToUnixNano int64 `json:"toUnixNano,string"`

	// The number of spans to start within the time interval represented by the Timestamp.
	SpanCount uint64 `json:"spanCount"`

	// The IDs of all distinct traces that have a representing span that starts within this time interval.
	TraceIDs []string `json:"traceIds"`

	// The number of spans with an error status that start within the time interval.
	ErrorSpanCount uint64 `json:"errorSpanCount"`

	// Average duration of the spans that start within the time interval, in milliseconds.
	AverageSpanDuration float64 `json:"averageSpanDuration"`

	// The number of log records emitted within the time interval.
	LogCount uint64 `json:"logCount"`

	// The number of log records with a severity of ERROR or higher emitted within the time interval.
	ErrorLogCount uint64 `json:"errorLogCount"`

	// The number of distinct metrics (by name and point kind) with data points within the time interval.
	MetricCount uint64 `json:"metricCount"`

	// The number of metric data points reported within the time interval.
	MetricDataPointCount uint64 `json:"metricDataPointCount"`
}
