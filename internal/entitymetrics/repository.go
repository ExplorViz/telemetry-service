package entitymetrics

import (
	"context"
	"sort"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"golang.org/x/sync/errgroup"

	"github.com/ExplorViz/telemetry-service/internal/instrumentation"
)

type Repository struct {
	Conn driver.Conn
}

type searchParams struct {
	// Starting timestamp given in nanoseconds since Unix epoch.
	// Only telemetry recorded at or after this timestamp is considered. For spans, this is the time at which they start.
	FromUnixNano *uint64

	// End timestamp given in nanoseconds since Unix epoch.
	// Only telemetry recorded before this timestamp is considered. For spans, this is the time at which they start.
	ToUnixNano *uint64

	// Git commit identifier with which the telemetry must be associated.
	CommitHash string
}

type spanMetricsRow struct {
	TelemetryKey        string
	SpanCount           float64
	TraceCount          float64
	ErrorSpanCount      float64
	AverageSpanDuration float64
}

type logMetricsRow struct {
	TelemetryKey  string
	LogCount      float64
	ErrorLogCount float64
}

type metricMetricsRow struct {
	TelemetryKey         string
	MetricCount          float64
	MetricDataPointCount float64
}

// Lowest severity number of the ERROR range, see https://opentelemetry.io/docs/specs/otel/logs/data-model/#field-severitynumber
const minErrorSeverity = 17

var metricTables = []string{
	"otel_metrics_sum",
	"otel_metrics_gauge",
	"otel_metrics_histogram",
	"otel_metrics_exponential_histogram",
}

// findEntityMetrics counts the spans, traces, logs and metrics that the entities of the given landscape produced,
// optionally restricted to a time range and a commit (see [searchParams]). Telemetry that is not attributed to an
// entity is ignored.
func (r *Repository) findEntityMetrics(ctx context.Context, landscapeToken string, params searchParams) (Summary, error) {
	var (
		spanRows   []spanMetricsRow
		logRows    []logMetricsRow
		metricRows []metricMetricsRow
	)

	eg, ctx := errgroup.WithContext(ctx)

	eg.Go(func() error {
		conditions, queryParams := buildConditions(landscapeToken, params, "SpanAttributes['vcs.ref.head.revision']")
		query := `
			SELECT
				ExplorvizTelemetryKey AS TelemetryKey,
				toFloat64(count()) AS SpanCount,
				toFloat64(uniqExact(TraceId)) AS TraceCount,
				toFloat64(countIf(StatusCode = 'Error')) AS ErrorSpanCount,
				avg(Duration) / 1e6 AS AverageSpanDuration
			FROM otel_traces
			WHERE ` + conditions + `
			GROUP BY ExplorvizTelemetryKey
		`
		span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_traces", query, queryParams)
		defer span.End()
		return r.Conn.Select(ctx, &spanRows, query, queryParams...)
	})

	eg.Go(func() error {
		conditions, queryParams := buildConditions(landscapeToken, params, "CommitHash")
		queryParams = append(queryParams, clickhouse.Named("minErrorSeverity", uint64(minErrorSeverity)))
		query := `
			SELECT
				ExplorvizTelemetryKey AS TelemetryKey,
				toFloat64(count()) AS LogCount,
				toFloat64(countIf(SeverityNumber >= @minErrorSeverity)) AS ErrorLogCount
			FROM otel_logs
			WHERE ` + conditions + `
			GROUP BY ExplorvizTelemetryKey
		`
		span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_logs", query, queryParams)
		defer span.End()
		return r.Conn.Select(ctx, &logRows, query, queryParams...)
	})

	eg.Go(func() error {
		conditions, queryParams := buildConditions(landscapeToken, params, "CommitHash")

		// One row per entity and metric for each point kind, since metrics of different kinds may share a name.
		tableQueries := make([]string, 0, len(metricTables))
		for _, table := range metricTables {
			tableQueries = append(tableQueries, `
				SELECT
					ExplorvizTelemetryKey AS TelemetryKey,
					MetricName,
					count() AS DataPointCount
				FROM `+table+`
				WHERE `+conditions+`
				GROUP BY ExplorvizTelemetryKey, MetricName
			`)
		}

		query := `
			SELECT
				TelemetryKey,
				toFloat64(count()) AS MetricCount,
				toFloat64(sum(DataPointCount)) AS MetricDataPointCount
			FROM (` + strings.Join(tableQueries, " UNION ALL ") + `)
			GROUP BY TelemetryKey
		`
		span := instrumentation.StartClickHouseSpan(ctx, "SELECT "+strings.Join(metricTables, " "), query, queryParams)
		defer span.End()

		return r.Conn.Select(ctx, &metricRows, query, queryParams...)
	})

	if err := eg.Wait(); err != nil {
		return Summary{}, err
	}

	return Summary{Entities: mergeRows(spanRows, logRows, metricRows)}, nil
}

// buildConditions returns the WHERE conditions shared by the queries of all signals, along with their parameters.
// The column that holds the commit differs between the tables.
func buildConditions(landscapeToken string, params searchParams, commitColumn string) (string, []any) {
	queryParams := make([]any, 0, 5)
	var conditions strings.Builder

	conditions.WriteString("ExplorvizTokenId = @landscapeToken AND ExplorvizTelemetryKey != ''")
	queryParams = append(queryParams, clickhouse.Named("landscapeToken", landscapeToken))

	if params.FromUnixNano != nil {
		conditions.WriteString(" AND Timestamp_ns >= @from")
		queryParams = append(queryParams, clickhouse.Named("from", *params.FromUnixNano))
	}

	if params.ToUnixNano != nil {
		conditions.WriteString(" AND Timestamp_ns < @to")
		queryParams = append(queryParams, clickhouse.Named("to", *params.ToUnixNano))
	}

	if params.CommitHash != "" {
		conditions.WriteString(" AND " + commitColumn + " = @commit")
		queryParams = append(queryParams, clickhouse.Named("commit", params.CommitHash))
	}

	return conditions.String(), queryParams
}

// mergeRows combines the metrics of the individual signals per entity, sorted by telemetry key.
// Every entity gets all count metrics: those of a signal in which the entity does not occur are zero.
func mergeRows(spanRows []spanMetricsRow, logRows []logMetricsRow, metricRows []metricMetricsRow) []EntityMetrics {
	metricsByKey := make(map[string]map[string]float64)

	metricsOf := func(telemetryKey string) map[string]float64 {
		metrics, ok := metricsByKey[telemetryKey]
		if !ok {
			metrics = make(map[string]float64, len(countMetrics)+1)
			for _, name := range countMetrics {
				metrics[name] = 0
			}
			metricsByKey[telemetryKey] = metrics
		}
		return metrics
	}

	for _, row := range spanRows {
		metrics := metricsOf(row.TelemetryKey)
		metrics[MetricSpanCount] = row.SpanCount
		metrics[MetricTraceCount] = row.TraceCount
		metrics[MetricErrorSpanCount] = row.ErrorSpanCount
		metrics[MetricAverageSpanDuration] = row.AverageSpanDuration
	}

	for _, row := range logRows {
		metrics := metricsOf(row.TelemetryKey)
		metrics[MetricLogCount] = row.LogCount
		metrics[MetricErrorLogCount] = row.ErrorLogCount
	}

	for _, row := range metricRows {
		metrics := metricsOf(row.TelemetryKey)
		metrics[MetricMetricCount] = row.MetricCount
		metrics[MetricMetricDataPointCount] = row.MetricDataPointCount
	}

	entities := make([]EntityMetrics, 0, len(metricsByKey))
	for telemetryKey, metrics := range metricsByKey {
		entities = append(entities, EntityMetrics{TelemetryKey: telemetryKey, Metrics: metrics})
	}
	sort.Slice(entities, func(i, j int) bool {
		return entities[i].TelemetryKey < entities[j].TelemetryKey
	})

	return entities
}
