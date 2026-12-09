package logs

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/ExplorViz/telemetry-service/internal/testdb"
)

// Time of the test telemetry in nanoseconds since Unix epoch.
const base = int64(1_700_000_010 * time.Second)

func at(seconds int64) int64 {
	return base + seconds*int64(time.Second)
}

func ptr[T any](v T) *T {
	return &v
}

// newRepository returns a repository for a database with five logs of the entities "a" and "b",
// where the logs l3 and l4 only differ in their ID. A sixth log belongs to another landscape.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	a := testdb.Entity{Key: "a", Service: "svc-a"}
	b := testdb.Entity{Key: "b", Service: "svc-b"}

	testdb.InsertLogs(t, conn,
		testdb.Log{Entity: a, ID: "l1", Time: at(0), Body: "order received", Severity: 9, SeverityText: "INFO", TraceID: "t1", SpanID: "s1"},
		testdb.Log{Entity: b, ID: "l2", Time: at(1), Body: "customer not found", Severity: 17, SeverityText: "ERROR", TraceID: "t1", SpanID: "s2"},
		testdb.Log{Entity: a, ID: "l3", Time: at(2), Body: "retrying request", Severity: 13, SeverityText: "WARN"},
		testdb.Log{Entity: a, ID: "l4", Time: at(2), Body: "retrying request", Severity: 13, SeverityText: "WARN"},
		testdb.Log{
			Entity: testdb.Entity{Key: "a", Service: "svc-a", Commit: "abc", Attributes: map[string]string{"http.route": "/health"}},
			ID:     "l5", Time: at(3), Body: "order shipped", Severity: 9, SeverityText: "INFO",
		},
		testdb.Log{Entity: testdb.Entity{Token: "other-token", Key: "a"}, ID: "l6", Time: at(0), Body: "order received", Severity: 21, SeverityText: "FATAL"},
	)

	return Repository{Conn: conn}
}

func logIDs(logs []Log) []string {
	ids := make([]string, len(logs))
	for i, log := range logs {
		ids[i] = log.ID
	}
	return ids
}

func TestFindLogs(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	t.Run("returns log details", func(t *testing.T) {
		logs, err := repo.findLogs(ctx, testdb.Token, LogSearchParams{SpanID: ptr("s2")}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(logs) != 1 {
			t.Fatalf("got %d logs, want 1", len(logs))
		}

		log := logs[0]
		if log.ID != "l2" || log.MessageBody != "customer not found" || log.TimeUnixNano != at(1) || log.TelemetryKey != "b" ||
			log.ServiceName != "svc-b" || log.Severity != 17 || log.SeverityText != "ERROR" || log.TraceID != "t1" {
			t.Errorf("got unexpected log %+v", log)
		}
	})

	orderings := map[string]struct {
		sortBy LogSearchSorting
		want   []string
	}{
		"newest":   {SortNewest, []string{"l5", "l3", "l4", "l2", "l1"}},
		"oldest":   {SortOldest, []string{"l1", "l2", "l3", "l4", "l5"}},
		"severity": {SortHighestSeverity, []string{"l2", "l3", "l4", "l5", "l1"}},
	}

	for name, ordering := range orderings {
		t.Run("sorts by "+name, func(t *testing.T) {
			logs, err := repo.findLogs(ctx, testdb.Token, LogSearchParams{SortBy: ordering.sortBy}, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := logIDs(logs); !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})

		t.Run("pages by "+name, func(t *testing.T) {
			params := LogSearchParams{SortBy: ordering.sortBy}

			// A page ends between the two logs that only differ in their ID
			var got []string
			for range len(ordering.want) + 1 {
				logs, err := repo.findLogs(ctx, testdb.Token, params, 3)
				if err != nil {
					t.Fatal(err)
				}
				if len(logs) == 0 {
					break
				}

				got = append(got, logIDs(logs)...)
				last := logs[len(logs)-1]
				params.Cursor = &LogSearchCursor{
					LogID:          last.ID,
					Timestamp:      uint64(last.TimeUnixNano),
					SeverityNumber: uint64(last.Severity),
				}
			}

			if !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})
	}

	filters := map[string]struct {
		params LogSearchParams
		want   []string
	}{
		"message":          {LogSearchParams{MessageBody: ptr("order")}, []string{"l1", "l5"}},
		"all search terms": {LogSearchParams{MessageBody: ptr("order shipped")}, []string{"l5"}},
		"attribute keys":   {LogSearchParams{MessageBody: ptr("http.route"), IncludeAttribKeys: true}, []string{"l5"}},
		"attribute values": {LogSearchParams{MessageBody: ptr("/health"), IncludeAttribVals: true}, []string{"l5"}},
		"message only":     {LogSearchParams{MessageBody: ptr("http.route")}, []string{}},
		"service":          {LogSearchParams{ServiceName: ptr("svc-b")}, []string{"l2"}},
		"telemetry key":    {LogSearchParams{TelemetryKey: ptr("b")}, []string{"l2"}},
		"severity range":   {LogSearchParams{MinSeverity: ptr(uint64(13)), MaxSeverity: ptr(uint64(16))}, []string{"l3", "l4"}},
		"severity text":    {LogSearchParams{SeverityText: ptr("ERROR")}, []string{"l2"}},
		"trace":            {LogSearchParams{TraceID: ptr("t1")}, []string{"l1", "l2"}},
		"commit":           {LogSearchParams{CommitHash: ptr("abc")}, []string{"l5"}},
		"time range":       {LogSearchParams{FromUnixNano: ptr(uint64(at(1))), ToUnixNano: ptr(uint64(at(3)))}, []string{"l2", "l3", "l4"}},
	}

	for name, filter := range filters {
		t.Run("filters by "+name, func(t *testing.T) {
			filter.params.SortBy = SortOldest

			logs, err := repo.findLogs(ctx, testdb.Token, filter.params, 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := logIDs(logs); !slices.Equal(got, filter.want) {
				t.Errorf("got %v, want %v", got, filter.want)
			}
		})
	}
}

func TestFindLogLevels(t *testing.T) {
	repo := newRepository(t)

	levels, err := repo.findLogLevels(context.Background(), testdb.Token)
	if err != nil {
		t.Fatal(err)
	}

	slices.Sort(levels)
	if want := []string{"ERROR", "INFO", "WARN"}; !slices.Equal(levels, want) {
		t.Errorf("got %v, want %v", levels, want)
	}
}
