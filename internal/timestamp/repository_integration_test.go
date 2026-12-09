package timestamp

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ExplorViz/telemetry-service/internal/testdb"
)

// Start time of the test telemetry in seconds since Unix epoch, which is the start of a bucket.
const baseSec = int64(1_700_000_010)

const (
	sec        = uint64(time.Second)
	bucketSize = 10 * sec
)

func at(seconds int64) int64 {
	return (baseSec + seconds) * int64(time.Second)
}

// newRepository returns a repository for a database with telemetry in the buckets that start at 0s, 10s and 30s,
// where only logs and metrics exist in the bucket at 30s. The bucket at 20s has telemetry of a commit.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	a := testdb.Entity{Key: "a"}
	committed := testdb.Entity{Key: "a", Commit: "abc"}
	other := testdb.Entity{Token: "other-token", Key: "a"}

	testdb.InsertSpans(t, conn,
		testdb.Span{Entity: a, TraceID: "t1", SpanID: "s1", Start: at(0), Duration: 2 * sec},
		testdb.Span{Entity: a, TraceID: "t1", SpanID: "s2", Start: at(1), Duration: 4 * sec, StatusCode: "Error"},
		testdb.Span{Entity: a, TraceID: "t2", SpanID: "s3", Start: at(9), Duration: 6 * sec},
		testdb.Span{Entity: a, TraceID: "t2", SpanID: "s4", Start: at(10), Duration: 1 * sec},
		testdb.Span{Entity: committed, TraceID: "t3", SpanID: "s5", Start: at(20), Duration: 1 * sec},
		testdb.Span{Entity: other, TraceID: "t4", SpanID: "s6", Start: at(0), Duration: 1 * sec},
	)

	testdb.InsertLogs(t, conn,
		testdb.Log{Entity: a, ID: "l1", Time: at(2), Severity: 9},
		testdb.Log{Entity: a, ID: "l2", Time: at(3), Severity: 17},
		testdb.Log{Entity: a, ID: "l3", Time: at(4), Severity: 21},
		testdb.Log{Entity: a, ID: "l4", Time: at(30), Severity: 9},
		testdb.Log{Entity: committed, ID: "l5", Time: at(20), Severity: 17},
		testdb.Log{Entity: other, ID: "l6", Time: at(0), Severity: 17},
	)

	testdb.InsertSums(t, conn,
		testdb.MetricPoint{Entity: a, Name: "requests", Time: baseSec + 10, Value: 1},
		testdb.MetricPoint{Entity: a, Name: "requests", Time: baseSec + 11, Value: 2},
		testdb.MetricPoint{Entity: a, Name: "requests", Time: baseSec + 30, Value: 3},
		testdb.MetricPoint{Entity: committed, Name: "requests", Time: baseSec + 20, Value: 4},
	)
	// A gauge that shares its name with a sum is a different metric
	testdb.InsertGauges(t, conn,
		testdb.MetricPoint{Entity: a, Name: "requests", Time: baseSec + 12, Value: 1},
		testdb.MetricPoint{Entity: a, Name: "memory", Time: baseSec + 13, Value: 1},
	)
	testdb.InsertHistograms(t, conn, testdb.MetricPoint{Entity: a, Name: "latency", Time: baseSec + 14, Count: 1})
	testdb.InsertExpHistograms(t, conn, testdb.MetricPoint{Entity: a, Name: "size", Time: baseSec + 15, Count: 1})

	return Repository{Conn: conn}
}

func TestFindTimestamps(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	find := func(t *testing.T, newest uint64, oldest uint64, commit string) []Timestamp {
		t.Helper()
		ts, err := repo.findTimestamps(ctx, testdb.Token, newest, oldest, bucketSize, commit)
		if err != nil {
			t.Fatal(err)
		}
		for i := range ts {
			slices.Sort(ts[i].TraceIDs)
		}
		return ts
	}

	first := Timestamp{
		FromUnixNano: at(0), ToUnixNano: at(10),
		SpanCount: 3, TraceIDs: []string{"t1", "t2"}, ErrorSpanCount: 1, AverageSpanDuration: 4000,
		LogCount: 3, ErrorLogCount: 2,
	}
	second := Timestamp{
		FromUnixNano: at(10), ToUnixNano: at(20),
		SpanCount: 1, TraceIDs: []string{"t2"}, AverageSpanDuration: 1000,
		MetricCount: 5, MetricDataPointCount: 6,
	}

	expect := func(t *testing.T, got []Timestamp, want []Timestamp) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
	}

	t.Run("counts telemetry of buckets with spans", func(t *testing.T) {
		expect(t, find(t, 0, 0, ""), []Timestamp{first, second})
	})

	t.Run("skips buckets up to the newest known one", func(t *testing.T) {
		expect(t, find(t, uint64(at(0)), 0, ""), []Timestamp{second})
	})

	t.Run("includes buckets before the oldest known one", func(t *testing.T) {
		expect(t, find(t, uint64(at(10)), uint64(at(10)), ""), []Timestamp{first})
	})

	t.Run("restricts commit", func(t *testing.T) {
		expect(t, find(t, 0, 0, "abc"), []Timestamp{{
			FromUnixNano: at(20), ToUnixNano: at(30),
			SpanCount: 1, TraceIDs: []string{"t3"}, AverageSpanDuration: 1000,
			LogCount: 1, ErrorLogCount: 1,
			MetricCount: 1, MetricDataPointCount: 1,
		}})
	})

	t.Run("is empty without spans", func(t *testing.T) {
		expect(t, find(t, uint64(at(30)), 0, ""), []Timestamp{})
	})
}
