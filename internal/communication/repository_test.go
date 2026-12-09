package communication

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ExplorViz/telemetry-service/internal/testdb"
)

// Start time of the test telemetry in nanoseconds since Unix epoch.
const base = int64(1_700_000_010 * time.Second)

const sec = uint64(time.Second)

func at(seconds int64) int64 {
	return base + seconds*int64(time.Second)
}

// newRepository returns a repository for a database in which entities "a" and "b" call each other,
// "d" calls "a" as part of a commit, and "a" calls "b" in another landscape.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	a := testdb.Entity{Key: "a"}
	b := testdb.Entity{Key: "b"}

	testdb.InsertSpans(t, conn,
		testdb.Span{Entity: a, TraceID: "t1", SpanID: "a1", Start: at(0), Duration: 5 * sec},
		testdb.Span{Entity: b, TraceID: "t1", SpanID: "b1", ParentID: "a1", FuncName: "load", Start: at(1), Duration: 2 * sec},
		testdb.Span{Entity: b, TraceID: "t1", SpanID: "b2", ParentID: "a1", FuncName: "store", Start: at(3), Duration: 1 * sec},
		testdb.Span{Entity: a, TraceID: "t1", SpanID: "a2", ParentID: "b1", FuncName: "notify", Start: at(2), Duration: 4 * sec},

		testdb.Span{Entity: testdb.Entity{Key: "d", Commit: "abc"}, TraceID: "t2", SpanID: "d1", Start: at(10), Duration: 3 * sec},
		testdb.Span{Entity: testdb.Entity{Key: "a", Commit: "abc"}, TraceID: "t2", SpanID: "a3", ParentID: "d1", FuncName: "notify", Start: at(11), Duration: 1 * sec},

		testdb.Span{Entity: testdb.Entity{Token: "other-token", Key: "a"}, TraceID: "t3", SpanID: "x1", Start: at(0), Duration: 1 * sec},
		testdb.Span{Entity: testdb.Entity{Token: "other-token", Key: "b"}, TraceID: "t3", SpanID: "x2", ParentID: "x1", Start: at(0), Duration: 1 * sec},
	)

	return Repository{Conn: conn}
}

func TestFindCommunication(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	find := func(t *testing.T, params commSearchParams) CommSummary {
		t.Helper()
		summary, err := repo.findCommunication(ctx, testdb.Token, params)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(summary.Comms, func(x, y Comm) int { return strings.Compare(x.ID, y.ID) })
		return summary
	}

	t.Run("combines calls of both directions", func(t *testing.T) {
		summary := find(t, commSearchParams{})

		want := CommSummary{
			Comms: []Comm{
				{
					ID: "a-b", Name: "a - b", SourceTelemetryKey: "a", TargetTelemetryKey: "b", Bidirectional: true,
					FromUnixNano: at(1), ToUnixNano: at(6),
					Metrics: map[string]float64{"requestCount": 3, "functionCount": 3, "executionTime": float64(7 * sec)},
				},
				{
					ID: "d-a", Name: "d - a", SourceTelemetryKey: "d", TargetTelemetryKey: "a", Bidirectional: false,
					FromUnixNano: at(11), ToUnixNano: at(12),
					Metrics: map[string]float64{"requestCount": 1, "functionCount": 1, "executionTime": float64(1 * sec)},
				},
			},
			FromUnixNano: at(1),
			ToUnixNano:   at(12),
			MetricsSummary: map[string]MetricRange{
				"requestCount":  {Min: 1, Max: 3},
				"functionCount": {Min: 1, Max: 3},
				"executionTime": {Min: float64(1 * sec), Max: float64(7 * sec)},
			},
		}
		if !reflect.DeepEqual(summary, want) {
			t.Errorf("got  %+v\nwant %+v", summary, want)
		}
	})

	commIDs := func(summary CommSummary) []string {
		ids := make([]string, len(summary.Comms))
		for i, comm := range summary.Comms {
			ids[i] = comm.ID
		}
		return ids
	}

	from, to := uint64(at(2)), uint64(at(3))
	filters := map[string]struct {
		params commSearchParams
		want   []string
	}{
		"trace":      {commSearchParams{TraceID: "t2"}, []string{"d-a"}},
		"commit":     {commSearchParams{CommitHash: "abc"}, []string{"d-a"}},
		"time range": {commSearchParams{FromUnixNano: &from, ToUnixNano: &to}, []string{"b-a"}},
	}

	for name, filter := range filters {
		t.Run("filters by "+name, func(t *testing.T) {
			if got := commIDs(find(t, filter.params)); !slices.Equal(got, filter.want) {
				t.Errorf("got %v, want %v", got, filter.want)
			}
		})
	}

	t.Run("is empty without communication", func(t *testing.T) {
		summary, err := repo.findCommunication(ctx, "unknown-token", commSearchParams{})
		if err != nil {
			t.Fatal(err)
		}
		if summary.Comms == nil || len(summary.Comms) != 0 || summary.MetricsSummary == nil {
			t.Errorf("got %+v, want empty summary", summary)
		}
	})
}
