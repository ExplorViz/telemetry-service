package function

import (
	"context"
	"math"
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
// "d" calls "a", and "c" calls "a" as part of a commit.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	a := testdb.Entity{Key: "a"}
	b := testdb.Entity{Key: "b"}

	testdb.InsertSpans(t, conn,
		testdb.Span{Entity: a, SpanID: "a1", Start: at(0), Duration: 9 * sec},
		testdb.Span{Entity: b, SpanID: "b1", ParentID: "a1", EntityID: "fn-load", FuncName: "load", Start: at(1), Duration: 2 * sec},
		testdb.Span{Entity: b, SpanID: "b2", ParentID: "a1", EntityID: "fn-load", FuncName: "load", Start: at(4), Duration: 1 * sec},
		testdb.Span{Entity: a, SpanID: "a2", ParentID: "b1", EntityID: "fn-notify", FuncName: "notify", Start: at(2), Duration: 4 * sec},

		testdb.Span{Entity: testdb.Entity{Key: "d"}, SpanID: "d1", Start: at(10), Duration: 3 * sec},
		testdb.Span{Entity: a, SpanID: "a3", ParentID: "d1", EntityID: "fn-notify", FuncName: "notify", Start: at(11), Duration: 1 * sec},

		testdb.Span{Entity: testdb.Entity{Key: "c", Commit: "abc"}, SpanID: "c1", Start: at(20), Duration: 3 * sec},
		testdb.Span{
			Entity: testdb.Entity{Key: "a", Commit: "abc"},
			SpanID: "a4", ParentID: "c1", EntityID: "fn-notify", FuncName: "notify", Start: at(21), Duration: 1 * sec,
		},
	)

	return Repository{Conn: conn}
}

func TestFindCommFunctions(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	find := func(t *testing.T, freqs []funcRequest, from uint64, to uint64, commit string) []FunctionCall {
		t.Helper()
		fns, err := repo.findCommFunctions(ctx, testdb.Token, freqs, from, to, commit)
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(fns, func(x, y FunctionCall) int { return strings.Compare(x.ID, y.ID) })
		return fns
	}

	expect := func(t *testing.T, got []FunctionCall, want []FunctionCall) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}

	t.Run("aggregates calls of both directions", func(t *testing.T) {
		fns := find(t, []funcRequest{{SourceTelemetryKey: "a", TargetTelemetryKey: "b"}}, 0, math.MaxInt64, "")
		expect(t, fns, []FunctionCall{
			{ID: "fn-load", FuncName: "load", IsForward: true, CallCount: 2, ExecutionTime: 3 * sec},
			{ID: "fn-notify", FuncName: "notify", IsForward: false, CallCount: 1, ExecutionTime: 4 * sec},
		})
	})

	t.Run("is forward if source calls target", func(t *testing.T) {
		// The source sorts after the target, which must not affect the direction
		fns := find(t, []funcRequest{{SourceTelemetryKey: "d", TargetTelemetryKey: "a"}}, 0, math.MaxInt64, "")
		expect(t, fns, []FunctionCall{
			{ID: "fn-notify", FuncName: "notify", IsForward: true, CallCount: 1, ExecutionTime: 1 * sec},
		})

		fns = find(t, []funcRequest{{SourceTelemetryKey: "a", TargetTelemetryKey: "d"}}, 0, math.MaxInt64, "")
		expect(t, fns, []FunctionCall{
			{ID: "fn-notify", FuncName: "notify", IsForward: false, CallCount: 1, ExecutionTime: 1 * sec},
		})
	})

	t.Run("restricts start time of called span", func(t *testing.T) {
		fns := find(t, []funcRequest{{SourceTelemetryKey: "a", TargetTelemetryKey: "b"}}, uint64(at(3)), uint64(at(4)), "")
		expect(t, fns, []FunctionCall{
			{ID: "fn-load", FuncName: "load", IsForward: true, CallCount: 1, ExecutionTime: 1 * sec},
		})
	})

	t.Run("restricts commit", func(t *testing.T) {
		request := []funcRequest{{SourceTelemetryKey: "c", TargetTelemetryKey: "a"}}

		expect(t, find(t, request, 0, math.MaxInt64, "abc"), []FunctionCall{
			{ID: "fn-notify", FuncName: "notify", IsForward: true, CallCount: 1, ExecutionTime: 1 * sec},
		})
		expect(t, find(t, request, 0, math.MaxInt64, ""), []FunctionCall{})
	})
}
