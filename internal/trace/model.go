package trace

// A TraceOverview is a surface-level summary of an OpenTelemetry trace.
type TraceOverview struct {
	TraceID string `json:"traceId"`

	// Name of the root span of the trace.
	Name string `json:"name"`

	// Minimum of the start times of all spans in the trace,
	// given in nanoseconds since the Unix epoch.
	StartUnixNano int64 `json:"startUnixNano,string"`

	// Maximum of the end times of all spans in the trace,
	// given in nanoseconds since the Unix epoch.
	EndUnixNano int64 `json:"endUnixNano,string"`

	// Number of spans that are part of this trace.
	SpanCount uint64 `json:"spanCount"`

	// The names of all services involved in the trace.
	Services []string `json:"services"`

	// Name of the service from which the root span originates.
	EntrypointService string `json:"entrypointService"`

	// The root span of the trace, where the trace enters the landscape.
	Entrypoint TraceEntrypoint `json:"entrypoint"`
}

// A TraceEntrypoint describes the root span of a trace. If a trace has several spans
// without a parent, or none because its root span is missing, it is the earliest of them.
type TraceEntrypoint struct {
	SpanID string `json:"spanId"`
	Kind   string `json:"kind"`

	// Lookup key of the entity to which the span belongs.
	TelemetryKey string `json:"telemetryKey,omitempty"`

	// Where the request comes from that started the trace, if the root span handles a request from
	// outside the landscape (span kind server or consumer) and the collector recorded its origin.
	Origin *TraceOrigin `json:"origin,omitempty"`
}

// A TraceOrigin describes where a request comes from that enters a service,
// as recorded by the ExplorViz collector in the explorviz.origin.* span attributes.
type TraceOrigin struct {
	// How the request reached the service: "http", "rpc", "messaging" or "unknown".
	Type string `json:"type"`

	// The client or peer address, or the destination a message was received from.
	Caller string `json:"caller,omitempty"`

	// The user agent of an HTTP client.
	UserAgent string `json:"userAgent,omitempty"`

	// The request as the service received it, e.g. "GET /orders/{id}".
	Request string `json:"request,omitempty"`

	// The system through which the request came, e.g. "kafka".
	System string `json:"system,omitempty"`
}

// A traceOverviewRow is a row of the trace catalog query, from which a [TraceOverview] is built.
type traceOverviewRow struct {
	TraceID           string
	Name              string
	StartUnixNano     int64
	EndUnixNano       int64
	SpanCount         uint64
	Services          []string
	EntrypointService string

	EntrypointSpanID       string
	EntrypointKind         string
	EntrypointTelemetryKey string

	OriginType      string
	OriginCaller    string
	OriginUserAgent string
	OriginRequest   string
	OriginSystem    string
}

func (r traceOverviewRow) overview() TraceOverview {
	var origin *TraceOrigin
	if r.OriginType != "" {
		origin = &TraceOrigin{
			Type:      r.OriginType,
			Caller:    r.OriginCaller,
			UserAgent: r.OriginUserAgent,
			Request:   r.OriginRequest,
			System:    r.OriginSystem,
		}
	}

	return TraceOverview{
		TraceID:           r.TraceID,
		Name:              r.Name,
		StartUnixNano:     r.StartUnixNano,
		EndUnixNano:       r.EndUnixNano,
		SpanCount:         r.SpanCount,
		Services:          r.Services,
		EntrypointService: r.EntrypointService,
		Entrypoint: TraceEntrypoint{
			SpanID:       r.EntrypointSpanID,
			Kind:         r.EntrypointKind,
			TelemetryKey: r.EntrypointTelemetryKey,
			Origin:       origin,
		},
	}
}

// A Span is a detailed representation of an OpenTelemetry span.
type Span struct {
	SpanID       string `json:"spanId"`
	TraceID      string `json:"traceId"`
	ParentSpanID string `json:"parentSpanId,omitempty"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`

	TelemetryKey         string `json:"telemetryKey,omitempty"`
	ServiceName          string `json:"serviceName"`
	InstrumentationScope string `json:"instrumentationScope"`

	StartUnixNano int64 `json:"startUnixNano,string"`
	EndUnixNano   int64 `json:"endUnixNano,string"`

	SpanAttribs     map[string]string `json:"spanAttributes"`
	ResourceAttribs map[string]string `json:"resourceAttributes"`
}

// A SpanPair contains the span IDs of two spans that are in a parent-child relationship.
type SpanPair struct {
	ParentSpanID string `json:"parentSpanId"`
	ChildSpanID  string `json:"childSpanId"`
}

// A CommSpans is used for exchanging detailed span information
// on the spans from which a particular communication was derived.
type CommSpans struct {
	// Maps the ID of a span to the detailed span information.
	Spans map[string]Span `json:"spans"`

	// Contains each parent-child span pair from which the communication was derived.
	Pairs []SpanPair `json:"pairs"`
}

// A commSpansRequest represents a pair of visualization objects for which
// detailed information of spans involved in their communication should be retrieved.
type commSpansRequest struct {
	SourceTelemetryKey string `json:"source"`
	TargetTelemetryKey string `json:"target"`
}
