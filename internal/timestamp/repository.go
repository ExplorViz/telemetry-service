package timestamp

import (
	"context"
	"strings"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"golang.org/x/sync/errgroup"

	"github.com/ExplorViz/telemetry-service/internal/instrumentation"
)

type Repository struct {
	Conn driver.Conn
}

type logCountsRow struct {
	Bucket        int64
	LogCount      uint64
	ErrorLogCount uint64
}

type metricCountsRow struct {
	Bucket               int64
	MetricCount          uint64
	MetricDataPointCount uint64
}

// Lowest severity number of the ERROR range, see https://opentelemetry.io/docs/specs/otel/logs/data-model/#field-severitynumber
const minErrorSeverity = 17

var metricTables = []string{
	"otel_metrics_sum",
	"otel_metrics_gauge",
	"otel_metrics_histogram",
	"otel_metrics_exponential_histogram",
}

// Restricts logs and metric data points to the same landscape, time interval and commit as the spans.
const bucketConditions = `
	ExplorvizTokenId = @landscapeToken
	AND (Timestamp_ns >= @newest + @bucketSize OR Timestamp_ns < @oldest)
	AND CommitHash = @commit`

// findTimestamps searches the database for points in time at which spans belonging to the landscape identified by landscapeToken start.
// The resulting points in time are grouped into buckets of size bucketSizeNano. The searched time interval can be further restricted
// by specifying the newest and/or oldest already known timestamp. To restrict search for spans to those associated with a specific commit,
// the commitHash value can be used. If left empty, then the search is explicitly restricted to spans that have no associated commit.
//
// Each timestamp also counts the logs and metric data points of its bucket. Buckets without spans do not become timestamps,
// so logs and metric data points outside of them are not counted.
func (r *Repository) findTimestamps(
	ctx context.Context, landscapeToken string, newestUnixNano uint64, oldestUnixNano uint64, bucketSizeNano uint64, commitHash string,
) ([]Timestamp, error) {

	params := []any{
		clickhouse.Named("landscapeToken", landscapeToken),
		clickhouse.Named("bucketSize", bucketSizeNano),
		clickhouse.Named("newest", newestUnixNano),
		clickhouse.Named("oldest", oldestUnixNano),
		clickhouse.Named("commit", commitHash),
	}

	ts := []Timestamp{}
	var (
		logRows    []logCountsRow
		metricRows []metricCountsRow
	)

	eg, ctx := errgroup.WithContext(ctx)

	eg.Go(func() error {
		query := `
			WITH
				intDiv(Timestamp_ns, @bucketSize) * @bucketSize AS bucket
			SELECT
				bucket AS FromUnixNano,
				bucket + @bucketSize AS ToUnixNano,
				count() AS SpanCount,
				groupUniqArray(TraceId) AS TraceIDs,
				countIf(StatusCode = 'Error') AS ErrorSpanCount,
				avg(Duration) / 1e6 AS AverageSpanDuration
			FROM otel_traces
			WHERE
				ExplorvizTokenId = @landscapeToken
				AND (Timestamp_ns >= @newest + @bucketSize OR Timestamp_ns < @oldest)
				AND SpanAttributes['vcs.ref.head.revision'] = @commit
			GROUP BY bucket
			ORDER BY bucket;
		`
		span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_traces", query, params)
		defer span.End()
		return r.Conn.Select(ctx, &ts, query, params...)
	})

	eg.Go(func() error {
		query := `
			SELECT
				toInt64(intDiv(Timestamp_ns, @bucketSize) * @bucketSize) AS Bucket,
				count() AS LogCount,
				countIf(SeverityNumber >= @minErrorSeverity) AS ErrorLogCount
			FROM otel_logs
			WHERE ` + bucketConditions + `
			GROUP BY Bucket
		`
		logParams := append(append([]any{}, params...), clickhouse.Named("minErrorSeverity", uint64(minErrorSeverity)))
		span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_logs", query, logParams)
		defer span.End()
		return r.Conn.Select(ctx, &logRows, query, logParams...)
	})

	eg.Go(func() error {
		// One row per bucket and metric for each point kind, since metrics of different kinds may share a name.
		tableQueries := make([]string, 0, len(metricTables))
		for _, table := range metricTables {
			tableQueries = append(tableQueries, `
				SELECT
					toInt64(intDiv(Timestamp_ns, @bucketSize) * @bucketSize) AS Bucket,
					MetricName,
					count() AS DataPointCount
				FROM `+table+`
				WHERE `+bucketConditions+`
				GROUP BY Bucket, MetricName
			`)
		}
		query := `
			SELECT
				Bucket,
				count() AS MetricCount,
				sum(DataPointCount) AS MetricDataPointCount
			FROM (` + strings.Join(tableQueries, " UNION ALL ") + `)
			GROUP BY Bucket
		`
		span := instrumentation.StartClickHouseSpan(ctx, "SELECT "+strings.Join(metricTables, " "), query, params)
		defer span.End()
		return r.Conn.Select(ctx, &metricRows, query, params...)
	})

	if err := eg.Wait(); err != nil {
		return nil, err
	}

	addCounts(ts, logRows, metricRows)

	return ts, nil
}

// addCounts sets the log and metric counts of the timestamps to those of their bucket.
// Counts of buckets without a timestamp are dropped.
func addCounts(ts []Timestamp, logRows []logCountsRow, metricRows []metricCountsRow) {
	indexByBucket := make(map[int64]int, len(ts))
	for i, t := range ts {
		indexByBucket[t.FromUnixNano] = i
	}

	for _, row := range logRows {
		if i, ok := indexByBucket[row.Bucket]; ok {
			ts[i].LogCount = row.LogCount
			ts[i].ErrorLogCount = row.ErrorLogCount
		}
	}

	for _, row := range metricRows {
		if i, ok := indexByBucket[row.Bucket]; ok {
			ts[i].MetricCount = row.MetricCount
			ts[i].MetricDataPointCount = row.MetricDataPointCount
		}
	}
}
