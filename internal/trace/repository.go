package trace

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/ExplorViz/telemetry-service/internal/instrumentation"
)

type Repository struct {
	Conn driver.Conn
}

type searchSorting int

const (
	sortNewest searchSorting = iota
	sortOldest
	sortDuration
)

type traceSearchParams struct {
	FromUnixNano *uint64
	ToUnixNano   *uint64

	TelemetryKey *string
	ServiceName  *string

	CommitHash *string

	SortBy searchSorting

	// Limits the number of retrieved rows, for use with paginiation.
	Limit *uint64

	// Specifies the last received trace from the previous request.
	Cursor *traceSearchCursor
}

// A traceSearchCursor specifies the last seen trace from a prior request.
// This can be used for pagination.
type traceSearchCursor struct {
	TraceID   string
	Timestamp uint64
	Duration  uint64
}

// findLandscapeTraces searches the database for traces associated with the given landscape.
// The search space can be restricted using a variety of filter options (see [traceSearchParams]).
func (r *Repository) findLandscapeTraces(ctx context.Context, landscapeToken string, params traceSearchParams) ([]TraceOverview, error) {
	queryParams := make([]any, 0, 10)
	queryParams = append(queryParams, clickhouse.Named("landscapeToken", landscapeToken))

	var conditions strings.Builder

	if params.FromUnixNano != nil {
		conditions.WriteString(" AND Timestamp_ns >= @from")
		queryParams = append(queryParams, clickhouse.Named("from", *params.FromUnixNano))
	}

	if params.ToUnixNano != nil {
		conditions.WriteString(" AND Timestamp_ns < @to")
		queryParams = append(queryParams, clickhouse.Named("to", *params.ToUnixNano))
	}

	if params.ServiceName != nil {
		conditions.WriteString(" AND ExplorvizServiceName = @serviceName")
		queryParams = append(queryParams, clickhouse.Named("serviceName", *params.ServiceName))
	}

	if params.TelemetryKey != nil {
		conditions.WriteString(" AND ExplorvizTelemetryKey = @telemetryKey")
		queryParams = append(queryParams, clickhouse.Named("telemetryKey", *params.TelemetryKey))
	}

	if params.CommitHash != nil {
		conditions.WriteString(" AND CommitHash = @commitHash")
		queryParams = append(queryParams, clickhouse.Named("commitHash", *params.CommitHash))
	}

	queryCursor := ""
	if params.Cursor != nil {
		switch params.SortBy {
		case sortNewest:
			queryCursor = `
				HAVING
					StartUnixNano < @cursorTimestamp
					OR (StartUnixNano = @cursorTimestamp AND TraceId > @cursorId)`
		case sortOldest:
			queryCursor = `
				HAVING
					StartUnixNano > @cursorTimestamp
					OR (StartUnixNano = @cursorTimestamp AND TraceId > @cursorId)`

		case sortDuration:
			queryCursor = `
				HAVING
					EndUnixNano - StartUnixNano < @cursorDuration
					OR (
						EndUnixNano - StartUnixNano = @cursorDuration
						AND (
							StartUnixNano < @cursorTimestamp
							OR (StartUnixNano = @cursorTimestamp AND TraceId > @cursorId)
						)
					)`
		default:
			slog.Error("Received invalid sorting order", "SortBy", params.SortBy)
		}

		queryParams = append(queryParams,
			clickhouse.Named("cursorId", params.Cursor.TraceID),
			clickhouse.Named("cursorTimestamp", params.Cursor.Timestamp),
			clickhouse.Named("cursorDuration", params.Cursor.Duration),
		)
	}

	ordering := ""
	switch params.SortBy {
	case sortNewest:
		ordering += " ORDER BY StartUnixNano DESC, TraceId ASC"
	case sortOldest:
		ordering += " ORDER BY StartUnixNano ASC, TraceId ASC"
	case sortDuration:
		ordering += " ORDER BY EndUnixNano - StartUnixNano DESC, StartUnixNano DESC, TraceId ASC"
	default:
		slog.Error("Received invalid sorting order", "SortBy", params.SortBy)
	}

	queryLimit := ""
	if params.Limit != nil {
		queryLimit = " LIMIT @limit"
		queryParams = append(queryParams, clickhouse.Named("limit", *params.Limit))
	}

	// The entrypoint is the root span, or the earliest span if the trace has no single root:
	// argMin over (has a parent, start time, span ID) prefers spans without a parent, then earlier ones,
	// and picks the same span for every column.
	entry := func(column string) string {
		return "argMin(" + column + ", (notEmpty(ParentSpanId), Timestamp_ns, SpanId))"
	}

	query := `
		SELECT
			TraceId AS TraceID,
			COUNT(DISTINCT SpanId) AS SpanCount,
			` + entry("SpanName") + ` AS Name,
			groupUniqArray(firstNonDefault(ExplorvizServiceName, ServiceName)) AS Services,
			min(Timestamp_ns) AS StartUnixNano,
			max(Timestamp_ns + Duration) AS EndUnixNano,
			` + entry("firstNonDefault(ExplorvizServiceName, ServiceName)") + ` AS EntrypointService,
			` + entry("SpanId") + ` AS EntrypointSpanID,
			` + entry("SpanKind") + ` AS EntrypointKind,
			` + entry("ExplorvizTelemetryKey") + ` AS EntrypointTelemetryKey,
			` + entry("SpanAttributes['explorviz.origin.type']") + ` AS OriginType,
			` + entry("SpanAttributes['explorviz.origin.caller']") + ` AS OriginCaller,
			` + entry("SpanAttributes['explorviz.origin.useragent']") + ` AS OriginUserAgent,
			` + entry("SpanAttributes['explorviz.origin.request']") + ` AS OriginRequest,
			` + entry("SpanAttributes['explorviz.origin.system']") + ` AS OriginSystem
		FROM otel_traces
		WHERE TraceId IN (
			SELECT TraceId
			FROM otel_traces
			WHERE ExplorvizTokenId = @landscapeToken ` + conditions.String() + `
		)
		GROUP BY TraceId
		` + queryCursor + ordering + queryLimit

	rows := []traceOverviewRow{}

	span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_traces", query, queryParams)
	defer span.End()

	err := r.Conn.Select(ctx, &rows, query, queryParams...)
	if err != nil {
		return []TraceOverview{}, err
	}

	traces := make([]TraceOverview, len(rows))
	for i, row := range rows {
		traces[i] = row.overview()
	}

	return traces, nil
}

type spanSearchParams struct {
	// Text tokens to search within spans. By default, only the span name is searched
	SearchString *string

	// Reports whether the search string should also be applied to span and resource attribute keys
	IncludeAttribKeys bool

	// Reports whether the search string should also be applied to span and resource attribute values
	IncludeAttribVals bool

	TelemetryKey *string
	ServiceName  *string

	Kind *string

	FromUnixNano *uint64
	ToUnixNano   *uint64

	TraceID    *string
	CommitHash *string

	SortBy searchSorting

	// Limits the number of retrieved rows, for use with paginiation.
	Limit *uint64

	// Specifies the last received span from the previous request.
	Cursor *spanSearchCursor
}

// A spanSearchCursor specifies the last seen span from a prior request.
// This can be used for pagination.
type spanSearchCursor struct {
	SpanID    string
	Timestamp uint64
	Duration  uint64
}

// findLandscapeSpans searches the database for spans associated with the given landscape.
// The search space can be restricted using a variety of filter options (see [spanSearchParams]).
func (r *Repository) findLandscapeSpans(ctx context.Context, landscapeToken string, params spanSearchParams) ([]Span, error) {
	queryParams := make([]any, 0, 13)
	var conditions strings.Builder

	queryParams = append(queryParams, clickhouse.Named("landscapeToken", landscapeToken))

	if params.SearchString != nil {
		conditions.WriteString(" AND (hasAllTokens(Name, @name)")
		queryParams = append(queryParams, clickhouse.Named("name", *params.SearchString))

		if params.IncludeAttribKeys {
			conditions.WriteString(`
				OR (
					hasAllTokens(mapKeys(SpanAttributes), @name)
					OR hasAllTokens(mapKeys(ResourceAttributes), @name)
				)`)
		}

		if params.IncludeAttribVals {
			conditions.WriteString(`
				OR (
					hasAllTokens(mapValues(SpanAttributes), @name)
					OR hasAllTokens(mapValues(ResourceAttributes), @name)
				)`)
		}
		conditions.WriteString(")")
	}

	if params.ServiceName != nil {
		conditions.WriteString(" AND ExplorvizServiceName = @serviceName")
		queryParams = append(queryParams, clickhouse.Named("serviceName", *params.ServiceName))
	}

	if params.TelemetryKey != nil {
		conditions.WriteString(" AND ExplorvizTelemetryKey = @telemetryKey")
		queryParams = append(queryParams, clickhouse.Named("telemetryKey", *params.TelemetryKey))
	}

	if params.Kind != nil {
		conditions.WriteString(" AND SpanKind = @kind")
		queryParams = append(queryParams, clickhouse.Named("kind", *params.Kind))
	}

	if params.FromUnixNano != nil {
		conditions.WriteString(" AND Timestamp_ns >= @from")
		queryParams = append(queryParams, clickhouse.Named("from", *params.FromUnixNano))
	}

	if params.ToUnixNano != nil {
		conditions.WriteString(" AND Timestamp_ns < @to")
		queryParams = append(queryParams, clickhouse.Named("to", *params.ToUnixNano))
	}

	if params.TraceID != nil {
		conditions.WriteString(" AND TraceId = @traceId")
		queryParams = append(queryParams, clickhouse.Named("traceId", *params.TraceID))
	}

	if params.CommitHash != nil {
		conditions.WriteString(" AND CommitHash = @commitHash")
		queryParams = append(queryParams, clickhouse.Named("commitHash", *params.CommitHash))
	}

	if params.Cursor != nil {
		switch params.SortBy {
		case sortNewest:
			conditions.WriteString(`
				AND (
					Timestamp_ns < @cursorTimestamp
					OR (Timestamp_ns = @cursorTimestamp AND SpanId > @cursorId)
				)`)
		case sortOldest:
			conditions.WriteString(`
				AND (
					Timestamp_ns > @cursorTimestamp
					OR (Timestamp_ns = @cursorTimestamp AND SpanId > @cursorId)
				)`)

		case sortDuration:
			conditions.WriteString(`
				AND (
					Duration < @cursorDuration
					OR (
						Duration = @cursorDuration
						AND (
							Timestamp_ns < @cursorTimestamp
							OR (Timestamp_ns = @cursorTimestamp AND SpanId > @cursorId)
						)
					)
				)`)
		default:
			slog.Error("Received invalid sorting order", "SortBy", params.SortBy)
		}

		queryParams = append(queryParams,
			clickhouse.Named("cursorId", params.Cursor.SpanID),
			clickhouse.Named("cursorTimestamp", params.Cursor.Timestamp),
			clickhouse.Named("cursorDuration", params.Cursor.Duration),
		)
	}

	ordering := ""
	switch params.SortBy {
	case sortNewest:
		ordering += " ORDER BY Timestamp_ns DESC, SpanId ASC"
	case sortOldest:
		ordering += " ORDER BY Timestamp_ns ASC, SpanId ASC"
	case sortDuration:
		ordering += " ORDER BY Duration DESC, Timestamp_ns DESC, SpanId ASC"
	default:
		slog.Error("Received invalid sorting order", "SortBy", params.SortBy)
	}

	queryLimit := ""
	if params.Limit != nil {
		queryLimit = " LIMIT @limit"
		queryParams = append(queryParams, clickhouse.Named("limit", *params.Limit))
	}

	query := `SELECT
			SpanId AS SpanID,
			TraceId AS TraceID,
			ParentSpanId AS ParentSpanID,
			SpanName AS Name,
			SpanKind AS Kind,
			ExplorvizTelemetryKey AS TelemetryKey,
			ExplorvizServiceName AS ServiceName,
			ScopeName AS InstrumentationScope,
			Timestamp_ns AS StartUnixNano,
			Timestamp_ns + Duration AS EndUnixNano,
			SpanAttributes AS SpanAttribs,
			ResourceAttributes AS ResourceAttribs
		FROM otel_traces
		WHERE
			ExplorvizTokenId = @landscapeToken
			` + conditions.String() + ordering + queryLimit

	spans := []Span{}

	span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_traces", query, queryParams)
	defer span.End()

	err := r.Conn.Select(ctx, &spans, query, queryParams...)
	if err != nil {
		return []Span{}, err
	}

	return spans, nil
}

// findCommunicationSpans searches the database for any spans starting within the time span given by fromUnixNano (inclusive) and toUnixNano (exclusive)
// where the span has a parent span such that the span pair's visualization object IDs (telemetry keys) match any one of the provided [commSpansRequest]s.
// To restrict search for spans to those associated with a specific commit, the commitHash value can be used. If left empty, then the search is explicitly
// restricted to spans that have no associated commit. A limit and an offset can optionally be specified for pagination.
func (r *Repository) findCommunicationSpans(
	ctx context.Context, landscapeToken string, sreqs []commSpansRequest, fromUnixNano uint64, toUnixNano uint64, commitHash string, limit uint64, offset uint64,
) (CommSpans, error) {

	comms := make([]clickhouse.GroupSet, len(sreqs))
	for i, sreq := range sreqs {
		comms[i] = clickhouse.GroupSet{Value: []any{
			min(sreq.SourceTelemetryKey, sreq.TargetTelemetryKey),
			max(sreq.SourceTelemetryKey, sreq.TargetTelemetryKey),
		}}
	}

	params := []any{
		clickhouse.Named("landscapeToken", landscapeToken),
		clickhouse.Named("comms", comms),
		clickhouse.Named("from", fromUnixNano),
		clickhouse.Named("to", toUnixNano),
		clickhouse.Named("commit", commitHash),
	}

	queryLimit := ""
	if limit > 0 {
		queryLimit = "LIMIT " + strconv.FormatUint(limit, 10)
	}
	if offset > 0 {
		queryLimit += " OFFSET " + strconv.FormatUint(offset, 10)
	}

	query := `
		WITH comms AS (
			SELECT
				c.TraceId AS TraceId,

				c.SpanId AS ChildSpanId,
				c.SpanName AS ChildSpanName,
				c.SpanKind AS ChildSpanKind,
				c.ExplorvizTelemetryKey AS ChildTelemetryKey,
				c.ExplorvizServiceName AS ChildServiceName,
				c.ScopeName AS ChildScopeName,
				c.Timestamp_ns AS ChildStartTime,
				c.Timestamp_ns + c.Duration AS ChildEndTime,
				c.SpanAttributes AS ChildSpanAttributes,
				c.ResourceAttributes AS ChildResourceAttributes,

				p.SpanId AS ParentSpanId,
				p.ParentSpanId AS ParentParentSpanId,
				p.SpanName AS ParentSpanName,
				p.SpanKind AS ParentSpanKind,
				p.ExplorvizTelemetryKey AS ParentTelemetryKey,
				p.ExplorvizServiceName AS ParentServiceName,
				p.ScopeName AS ParentScopeName,
				p.Timestamp_ns AS ParentStartTime,
				p.Timestamp_ns + p.Duration AS ParentEndTime,
				p.SpanAttributes AS ParentSpanAttributes,
				p.ResourceAttributes AS ParentResourceAttributes
			FROM otel_traces c
			INNER JOIN otel_traces p
				ON c.ParentSpanId = p.SpanId
				AND c.ExplorvizTokenId = p.ExplorvizTokenId
			WHERE
				c.ExplorvizTokenId = @landscapeToken
				AND (
					least(c.ExplorvizTelemetryKey, p.ExplorvizTelemetryKey),
					greatest(c.ExplorvizTelemetryKey, p.ExplorvizTelemetryKey)
				) IN (@comms)
				AND c.Timestamp_ns >= @from
				AND c.Timestamp_ns <= @to
				AND c.SpanAttributes['vcs.ref.head.revision'] = @commit
		)

		// The spans are selected in a subquery, as ordering and limit would otherwise only apply to the last query of the union
		SELECT *
		FROM (
			SELECT
				TraceId AS TraceID,
				ChildSpanId AS SpanID,
				ParentSpanId AS ParentSpanID,
				ChildSpanName AS Name,
				ChildSpanKind AS Kind,
				ChildTelemetryKey AS TelemetryKey,
				ChildServiceName AS ServiceName,
				ChildScopeName AS InstrumentationScope,
				ChildStartTime AS StartUnixNano,
				ChildEndTime AS EndUnixNano,
				ChildSpanAttributes AS SpanAttribs,
				ChildResourceAttributes AS ResourceAttribs
			FROM comms

			UNION DISTINCT

			SELECT
				TraceId AS TraceID,
				ParentSpanId AS SpanID,
				ParentParentSpanId AS ParentSpanID,
				ParentSpanName AS Name,
				ParentSpanKind AS Kind,
				ParentTelemetryKey AS TelemetryKey,
				ParentServiceName AS ServiceName,
				ParentScopeName AS InstrumentationScope,
				ParentStartTime AS StartUnixNano,
				ParentEndTime AS EndUnixNano,
				ParentSpanAttributes AS SpanAttribs,
				ParentResourceAttributes AS ResourceAttribs
			FROM comms
		)
		ORDER BY StartUnixNano ASC, SpanID ASC
		` + queryLimit

	spans := []Span{}

	span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_traces otel_traces", query, params)
	defer span.End()

	err := r.Conn.Select(ctx, &spans, query, params...)
	if err != nil {
		return CommSpans{}, err
	}

	cs := CommSpans{
		Spans: make(map[string]Span, len(spans)),
		Pairs: make([]SpanPair, 0, len(spans)/2),
	}

	for _, span := range spans {
		cs.Spans[span.SpanID] = span
	}

	for _, span := range spans {
		if _, ok := cs.Spans[span.ParentSpanID]; ok {
			cs.Pairs = append(cs.Pairs, SpanPair{
				ParentSpanID: span.ParentSpanID,
				ChildSpanID:  span.SpanID,
			})
		}
	}

	return cs, nil
}

func (r Repository) deleteAll(ctx context.Context, landscapeToken string) error {
	return r.Conn.Exec(ctx, "DELETE FROM otel_traces WHERE ExplorvizTokenId = ?;", landscapeToken)
}
