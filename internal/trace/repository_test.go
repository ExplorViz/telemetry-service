package trace

import (
	"context"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ExplorViz/telemetry-service/internal/testdb"
)

// Start time of the test telemetry in nanoseconds since Unix epoch.
const base = int64(1_700_000_010 * time.Second)

const (
	sec = uint64(time.Second)
	ms  = uint64(time.Millisecond)
)

func at(seconds int64) int64 {
	return base + seconds*int64(time.Second)
}

func ptr[T any](v T) *T {
	return &v
}

// newRepository returns a repository for a database with three traces:
//
//   - t1 takes 5s: its root span of entity "a" handles a request from a browser and calls a function
//     of entity "b", which calls back into "a"
//   - t2 takes 1s and consists of a single span of entity "a" that belongs to a commit
//   - t3 takes 9s: its root span of entity "c" calls a function of entity "a"
//
// A fourth trace belongs to another landscape.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	a := testdb.Entity{Key: "a", Service: "svc-a"}
	b := testdb.Entity{Key: "b", Service: "svc-b"}
	c := testdb.Entity{Key: "c", Service: "svc-c"}

	testdb.InsertSpans(t, conn,
		testdb.Span{
			Entity: testdb.Entity{Key: "a", Service: "svc-a", Attributes: map[string]string{
				"explorviz.origin.type":      "http",
				"explorviz.origin.caller":    "10.0.0.3",
				"explorviz.origin.useragent": "Mozilla/5.0 Firefox/133.0",
				"explorviz.origin.request":   "POST /orders",
			}},
			TraceID: "t1", SpanID: "a1", Name: "handle order", Kind: "Server", Start: at(0), Duration: 5 * sec,
		},
		testdb.Span{Entity: b, TraceID: "t1", SpanID: "b1", ParentID: "a1", Name: "load customer", Kind: "Client", Start: at(1), Duration: 2 * sec},
		testdb.Span{Entity: a, TraceID: "t1", SpanID: "a2", ParentID: "b1", Name: "notify", Kind: "Internal", Start: at(2), Duration: 500 * ms},

		testdb.Span{
			Entity:  testdb.Entity{Key: "a", Service: "svc-a", Commit: "abc", Attributes: map[string]string{"http.route": "/health"}},
			TraceID: "t2", SpanID: "a3", Name: "check health", Kind: "Server", Start: at(10), Duration: 1 * sec,
		},

		testdb.Span{Entity: c, TraceID: "t3", SpanID: "c1", Name: "run report", Kind: "Server", Start: at(20), Duration: 9 * sec},
		testdb.Span{Entity: a, TraceID: "t3", SpanID: "a4", ParentID: "c1", Name: "load orders", Kind: "Client", Start: at(21), Duration: 1 * sec},

		testdb.Span{
			Entity:  testdb.Entity{Token: "other-token", Key: "a", Service: "svc-a"},
			TraceID: "t4", SpanID: "x1", Name: "handle order", Kind: "Server", Start: at(5), Duration: 1 * sec,
		},
	)

	return Repository{Conn: conn}
}

func traceIDs(traces []TraceOverview) []string {
	ids := make([]string, len(traces))
	for i, trace := range traces {
		ids[i] = trace.TraceID
	}
	return ids
}

func spanIDs(spans []Span) []string {
	ids := make([]string, len(spans))
	for i, span := range spans {
		ids[i] = span.SpanID
	}
	return ids
}

func TestFindLandscapeTraces(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	t.Run("summarizes traces", func(t *testing.T) {
		traces, err := repo.findLandscapeTraces(ctx, testdb.Token, traceSearchParams{SortBy: sortOldest, Limit: ptr(uint64(1))})
		if err != nil {
			t.Fatal(err)
		}
		if len(traces) != 1 {
			t.Fatalf("got %d traces, want 1", len(traces))
		}

		slices.Sort(traces[0].Services)
		want := TraceOverview{
			TraceID:           "t1",
			Name:              "handle order",
			StartUnixNano:     at(0),
			EndUnixNano:       at(5),
			SpanCount:         3,
			Services:          []string{"svc-a", "svc-b"},
			EntrypointService: "svc-a",
			Entrypoint: TraceEntrypoint{
				SpanID:       "a1",
				Kind:         "Server",
				TelemetryKey: "a",
				Origin: &TraceOrigin{
					Type:      "http",
					Caller:    "10.0.0.3",
					UserAgent: "Mozilla/5.0 Firefox/133.0",
					Request:   "POST /orders",
				},
			},
		}
		if !reflect.DeepEqual(traces[0], want) {
			t.Errorf("got %+v, want %+v", traces[0], want)
		}
	})

	t.Run("leaves out the origin if the collector recorded none", func(t *testing.T) {
		traces, err := repo.findLandscapeTraces(ctx, testdb.Token, traceSearchParams{SortBy: sortNewest, Limit: ptr(uint64(1))})
		if err != nil {
			t.Fatal(err)
		}

		want := TraceEntrypoint{SpanID: "c1", Kind: "Server", TelemetryKey: "c"}
		if len(traces) != 1 || !reflect.DeepEqual(traces[0].Entrypoint, want) {
			t.Errorf("got %+v, want one trace with entrypoint %+v", traces, want)
		}
	})

	t.Run("takes the earliest span as entrypoint if the root span is missing", func(t *testing.T) {
		conn := testdb.Open(t)
		testdb.InsertSpans(t, conn,
			testdb.Span{Entity: testdb.Entity{Key: "b"}, TraceID: "t5", SpanID: "b2", ParentID: "gone", Name: "late", Kind: "Internal", Start: at(2), Duration: sec},
			testdb.Span{Entity: testdb.Entity{Key: "a"}, TraceID: "t5", SpanID: "a5", ParentID: "gone", Name: "early", Kind: "Client", Start: at(1), Duration: sec},
		)

		repo := Repository{Conn: conn}
		traces, err := repo.findLandscapeTraces(ctx, testdb.Token, traceSearchParams{SortBy: sortOldest})
		if err != nil {
			t.Fatal(err)
		}

		want := TraceEntrypoint{SpanID: "a5", Kind: "Client", TelemetryKey: "a"}
		if len(traces) != 1 || traces[0].Name != "early" || !reflect.DeepEqual(traces[0].Entrypoint, want) {
			t.Errorf("got %+v, want one trace named early with entrypoint %+v", traces, want)
		}
	})

	orderings := map[string]struct {
		sortBy searchSorting
		want   []string
	}{
		"newest":   {sortNewest, []string{"t3", "t2", "t1"}},
		"oldest":   {sortOldest, []string{"t1", "t2", "t3"}},
		"duration": {sortDuration, []string{"t3", "t1", "t2"}},
	}

	for name, ordering := range orderings {
		t.Run("sorts by "+name, func(t *testing.T) {
			traces, err := repo.findLandscapeTraces(ctx, testdb.Token, traceSearchParams{SortBy: ordering.sortBy})
			if err != nil {
				t.Fatal(err)
			}
			if got := traceIDs(traces); !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})

		t.Run("pages by "+name, func(t *testing.T) {
			params := traceSearchParams{SortBy: ordering.sortBy, Limit: ptr(uint64(1))}

			var got []string
			for range len(ordering.want) + 1 {
				traces, err := repo.findLandscapeTraces(ctx, testdb.Token, params)
				if err != nil {
					t.Fatal(err)
				}
				if len(traces) == 0 {
					break
				}

				got = append(got, traceIDs(traces)...)
				last := traces[len(traces)-1]
				params.Cursor = &traceSearchCursor{
					TraceID:   last.TraceID,
					Timestamp: uint64(last.StartUnixNano),
					Duration:  uint64(last.EndUnixNano - last.StartUnixNano),
				}
			}

			if !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})
	}

	filters := map[string]struct {
		params traceSearchParams
		want   []string
	}{
		"service":       {traceSearchParams{ServiceName: ptr("svc-b")}, []string{"t1"}},
		"telemetry key": {traceSearchParams{TelemetryKey: ptr("c")}, []string{"t3"}},
		"commit":        {traceSearchParams{CommitHash: ptr("abc")}, []string{"t2"}},
		"time range":    {traceSearchParams{FromUnixNano: ptr(uint64(at(10))), ToUnixNano: ptr(uint64(at(20)))}, []string{"t2"}},
		"no match":      {traceSearchParams{ServiceName: ptr("svc-unknown")}, []string{}},
	}

	for name, filter := range filters {
		t.Run("filters by "+name, func(t *testing.T) {
			traces, err := repo.findLandscapeTraces(ctx, testdb.Token, filter.params)
			if err != nil {
				t.Fatal(err)
			}
			if got := traceIDs(traces); !slices.Equal(got, filter.want) {
				t.Errorf("got %v, want %v", got, filter.want)
			}
		})
	}
}

func TestFindLandscapeSpans(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	t.Run("returns span details", func(t *testing.T) {
		spans, err := repo.findLandscapeSpans(ctx, testdb.Token, spanSearchParams{TraceID: ptr("t2")})
		if err != nil {
			t.Fatal(err)
		}
		if len(spans) != 1 {
			t.Fatalf("got %d spans, want 1", len(spans))
		}

		span := spans[0]
		if span.SpanID != "a3" || span.TraceID != "t2" || span.ParentSpanID != "" || span.Name != "check health" ||
			span.Kind != "Server" || span.TelemetryKey != "a" || span.ServiceName != "svc-a" ||
			span.StartUnixNano != at(10) || span.EndUnixNano != at(11) || span.SpanAttribs["http.route"] != "/health" {
			t.Errorf("got unexpected span %+v", span)
		}
	})

	orderings := map[string]struct {
		sortBy searchSorting
		want   []string
	}{
		"newest":   {sortNewest, []string{"a4", "c1", "a3", "a2", "b1", "a1"}},
		"oldest":   {sortOldest, []string{"a1", "b1", "a2", "a3", "c1", "a4"}},
		"duration": {sortDuration, []string{"c1", "a1", "b1", "a4", "a3", "a2"}},
	}

	for name, ordering := range orderings {
		t.Run("sorts by "+name, func(t *testing.T) {
			spans, err := repo.findLandscapeSpans(ctx, testdb.Token, spanSearchParams{SortBy: ordering.sortBy})
			if err != nil {
				t.Fatal(err)
			}
			if got := spanIDs(spans); !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})

		t.Run("pages by "+name, func(t *testing.T) {
			params := spanSearchParams{SortBy: ordering.sortBy, Limit: ptr(uint64(4))}

			var got []string
			for range len(ordering.want) + 1 {
				spans, err := repo.findLandscapeSpans(ctx, testdb.Token, params)
				if err != nil {
					t.Fatal(err)
				}
				if len(spans) == 0 {
					break
				}

				got = append(got, spanIDs(spans)...)
				last := spans[len(spans)-1]
				params.Cursor = &spanSearchCursor{
					SpanID:    last.SpanID,
					Timestamp: uint64(last.StartUnixNano),
					Duration:  uint64(last.EndUnixNano - last.StartUnixNano),
				}
			}

			if !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})
	}

	filters := map[string]struct {
		params spanSearchParams
		want   []string
	}{
		"name":             {spanSearchParams{SearchString: ptr("load")}, []string{"b1", "a4"}},
		"attribute keys":   {spanSearchParams{SearchString: ptr("http.route"), IncludeAttribKeys: true}, []string{"a3"}},
		"attribute values": {spanSearchParams{SearchString: ptr("/health"), IncludeAttribVals: true}, []string{"a3"}},
		"name only":        {spanSearchParams{SearchString: ptr("http.route")}, []string{}},
		"service":          {spanSearchParams{ServiceName: ptr("svc-b")}, []string{"b1"}},
		"telemetry key":    {spanSearchParams{TelemetryKey: ptr("c")}, []string{"c1"}},
		"kind":             {spanSearchParams{Kind: ptr("Client")}, []string{"b1", "a4"}},
		"trace":            {spanSearchParams{TraceID: ptr("t3")}, []string{"c1", "a4"}},
		"commit":           {spanSearchParams{CommitHash: ptr("abc")}, []string{"a3"}},
		"time range":       {spanSearchParams{FromUnixNano: ptr(uint64(at(1))), ToUnixNano: ptr(uint64(at(10)))}, []string{"b1", "a2"}},
	}

	for name, filter := range filters {
		t.Run("filters by "+name, func(t *testing.T) {
			filter.params.SortBy = sortOldest

			spans, err := repo.findLandscapeSpans(ctx, testdb.Token, filter.params)
			if err != nil {
				t.Fatal(err)
			}
			if got := spanIDs(spans); !slices.Equal(got, filter.want) {
				t.Errorf("got %v, want %v", got, filter.want)
			}
		})
	}
}

func TestFindCommunicationSpans(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	find := func(t *testing.T, sreqs []commSpansRequest, from uint64, to uint64, commit string, limit uint64, offset uint64) CommSpans {
		t.Helper()
		cs, err := repo.findCommunicationSpans(ctx, testdb.Token, sreqs, from, to, commit, limit, offset)
		if err != nil {
			t.Fatal(err)
		}
		return cs
	}

	ids := func(cs CommSpans) []string {
		ids := make([]string, 0, len(cs.Spans))
		for id := range cs.Spans {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return ids
	}

	ab := []commSpansRequest{{SourceTelemetryKey: "a", TargetTelemetryKey: "b"}}

	t.Run("finds spans of both directions", func(t *testing.T) {
		cs := find(t, ab, 0, math.MaxInt64, "", 0, 0)

		if got, want := ids(cs), []string{"a1", "a2", "b1"}; !slices.Equal(got, want) {
			t.Errorf("got spans %v, want %v", got, want)
		}

		wantPairs := []SpanPair{{ParentSpanID: "a1", ChildSpanID: "b1"}, {ParentSpanID: "b1", ChildSpanID: "a2"}}
		if !reflect.DeepEqual(cs.Pairs, wantPairs) {
			t.Errorf("got pairs %v, want %v", cs.Pairs, wantPairs)
		}
	})

	t.Run("matches requests regardless of their direction", func(t *testing.T) {
		cs := find(t, []commSpansRequest{{SourceTelemetryKey: "a", TargetTelemetryKey: "c"}}, 0, math.MaxInt64, "", 0, 0)
		if got, want := ids(cs), []string{"a4", "c1"}; !slices.Equal(got, want) {
			t.Errorf("got spans %v, want %v", got, want)
		}
	})

	t.Run("restricts start time of called span", func(t *testing.T) {
		cs := find(t, ab, uint64(at(2)), uint64(at(3)), "", 0, 0)
		if got, want := ids(cs), []string{"a2", "b1"}; !slices.Equal(got, want) {
			t.Errorf("got spans %v, want %v", got, want)
		}
	})

	t.Run("restricts commit", func(t *testing.T) {
		if cs := find(t, ab, 0, math.MaxInt64, "abc", 0, 0); len(cs.Spans) != 0 || len(cs.Pairs) != 0 {
			t.Errorf("got %+v, want no spans", cs)
		}
	})

	t.Run("pages with limit and offset", func(t *testing.T) {
		if got, want := ids(find(t, ab, 0, math.MaxInt64, "", 2, 0)), []string{"a1", "b1"}; !slices.Equal(got, want) {
			t.Errorf("got first page %v, want %v", got, want)
		}
		if got, want := ids(find(t, ab, 0, math.MaxInt64, "", 2, 2)), []string{"a2"}; !slices.Equal(got, want) {
			t.Errorf("got second page %v, want %v", got, want)
		}
	})
}

func TestDeleteAll(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	if err := repo.deleteAll(ctx, testdb.Token); err != nil {
		t.Fatal(err)
	}

	spans, err := repo.findLandscapeSpans(ctx, testdb.Token, spanSearchParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(spans) != 0 {
		t.Errorf("got %d spans of the deleted landscape, want none", len(spans))
	}

	spans, err = repo.findLandscapeSpans(ctx, "other-token", spanSearchParams{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := spanIDs(spans), []string{"x1"}; !slices.Equal(got, want) {
		t.Errorf("got spans %v of the other landscape, want %v", got, want)
	}
}
