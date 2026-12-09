package entitymetrics

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/ExplorViz/telemetry-service/internal/testdb"
)

// Start time of the test telemetry in seconds since Unix epoch.
const baseSec = int64(1_700_000_010)

const sec = uint64(time.Second)

func at(seconds int64) int64 {
	return (baseSec + seconds) * int64(time.Second)
}

// newRepository returns a repository for a database in which entity "a" produced spans, logs and metrics,
// partly as part of a commit, and entity "b" only produced logs.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	a := testdb.Entity{Key: "a"}
	b := testdb.Entity{Key: "b"}
	committed := testdb.Entity{Key: "a", Commit: "abc"}
	unattributed := testdb.Entity{}
	other := testdb.Entity{Token: "other-token", Key: "a"}

	testdb.InsertSpans(t, conn,
		testdb.Span{Entity: a, TraceID: "t1", SpanID: "s1", Start: at(0), Duration: 2 * sec},
		testdb.Span{Entity: a, TraceID: "t1", SpanID: "s2", Start: at(1), Duration: 4 * sec, StatusCode: "Error"},
		testdb.Span{Entity: committed, TraceID: "t2", SpanID: "s3", Start: at(10), Duration: 6 * sec},
		testdb.Span{Entity: unattributed, TraceID: "t2", SpanID: "s4", Start: at(10), Duration: 1 * sec},
		testdb.Span{Entity: other, TraceID: "t3", SpanID: "s5", Start: at(0), Duration: 1 * sec},
	)

	testdb.InsertLogs(t, conn,
		testdb.Log{Entity: a, ID: "l1", Time: at(2), Severity: 9},
		testdb.Log{Entity: committed, ID: "l2", Time: at(10), Severity: 17},
		testdb.Log{Entity: b, ID: "l3", Time: at(3), Severity: 21},
		testdb.Log{Entity: unattributed, ID: "l4", Time: at(3), Severity: 21},
	)

	testdb.InsertSums(t, conn,
		testdb.MetricPoint{Entity: a, Name: "requests", Time: baseSec + 1, Value: 1},
		testdb.MetricPoint{Entity: a, Name: "requests", Time: baseSec + 2, Value: 2},
		testdb.MetricPoint{Entity: committed, Name: "requests", Time: baseSec + 10, Value: 3},
	)
	// A gauge that shares its name with a sum is a different metric
	testdb.InsertGauges(t, conn, testdb.MetricPoint{Entity: a, Name: "requests", Time: baseSec + 3, Value: 1})
	testdb.InsertHistograms(t, conn, testdb.MetricPoint{Entity: a, Name: "latency", Time: baseSec + 4, Count: 1})
	testdb.InsertExpHistograms(t, conn, testdb.MetricPoint{Entity: a, Name: "size", Time: baseSec + 5, Count: 1})

	return Repository{Conn: conn}
}

func TestFindEntityMetrics(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	expect := func(t *testing.T, params searchParams, want []EntityMetrics) {
		t.Helper()
		summary, err := repo.findEntityMetrics(ctx, testdb.Token, params)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(summary.Entities, want) {
			t.Errorf("got  %+v\nwant %+v", summary.Entities, want)
		}
	}

	t.Run("counts telemetry per entity", func(t *testing.T) {
		expect(t, searchParams{}, []EntityMetrics{
			{TelemetryKey: "a", Metrics: map[string]float64{
				MetricSpanCount: 3, MetricTraceCount: 2, MetricErrorSpanCount: 1, MetricAverageSpanDuration: 4000,
				MetricLogCount: 2, MetricErrorLogCount: 1,
				MetricMetricCount: 4, MetricMetricDataPointCount: 6,
			}},
			{TelemetryKey: "b", Metrics: map[string]float64{
				MetricSpanCount: 0, MetricTraceCount: 0, MetricErrorSpanCount: 0,
				MetricLogCount: 1, MetricErrorLogCount: 1,
				MetricMetricCount: 0, MetricMetricDataPointCount: 0,
			}},
		})
	})

	t.Run("restricts time range", func(t *testing.T) {
		from, to := uint64(at(1)), uint64(at(3))
		expect(t, searchParams{FromUnixNano: &from, ToUnixNano: &to}, []EntityMetrics{
			{TelemetryKey: "a", Metrics: map[string]float64{
				MetricSpanCount: 1, MetricTraceCount: 1, MetricErrorSpanCount: 1, MetricAverageSpanDuration: 4000,
				MetricLogCount: 1, MetricErrorLogCount: 0,
				MetricMetricCount: 1, MetricMetricDataPointCount: 2,
			}},
		})
	})

	t.Run("restricts commit", func(t *testing.T) {
		expect(t, searchParams{CommitHash: "abc"}, []EntityMetrics{
			{TelemetryKey: "a", Metrics: map[string]float64{
				MetricSpanCount: 1, MetricTraceCount: 1, MetricErrorSpanCount: 0, MetricAverageSpanDuration: 6000,
				MetricLogCount: 1, MetricErrorLogCount: 1,
				MetricMetricCount: 1, MetricMetricDataPointCount: 1,
			}},
		})
	})

	t.Run("is empty without telemetry", func(t *testing.T) {
		summary, err := repo.findEntityMetrics(ctx, "unknown-token", searchParams{})
		if err != nil {
			t.Fatal(err)
		}
		if summary.Entities == nil || len(summary.Entities) != 0 {
			t.Errorf("got %+v, want empty non-nil list", summary.Entities)
		}
	})
}
