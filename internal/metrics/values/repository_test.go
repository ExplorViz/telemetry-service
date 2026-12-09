package values

import (
	"context"
	"reflect"
	"testing"

	"github.com/ExplorViz/telemetry-service/internal/testdb"
)

// Time of the test telemetry in seconds since Unix epoch, which is the start of a bin for every window.
const baseSec = int64(1_700_006_400)

func ptr[T any](v T) *T {
	return &v
}

func milli(seconds int64) int64 {
	return (baseSec + seconds) * 1000
}

// newRepository returns a repository for a database in which two instances of entity "a" and
// one instance of entity "b" report the metric "load" as sum, gauge and histogram.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	instance := func(key string, service string, id string) testdb.Entity {
		return testdb.Entity{Key: key, Service: service, Attributes: map[string]string{"instance": id}}
	}
	a1 := instance("a", "svc-a", "1")
	a2 := instance("a", "svc-a", "2")
	b1 := instance("b", "svc-b", "1")

	points := []testdb.MetricPoint{
		// First bin of the 1h window
		{Entity: a1, Name: "load", Time: baseSec, Value: 5},
		{Entity: a1, Name: "load", Time: baseSec + 1, Value: 7},
		{Entity: a2, Name: "load", Time: baseSec + 2, Value: 3},
		{Entity: b1, Name: "load", Time: baseSec + 3, Value: 20},
		// Second bin of the 1h window
		{Entity: a1, Name: "load", Time: baseSec + 15, Value: 9},
		// Other metrics and landscapes
		{Entity: a1, Name: "other", Time: baseSec, Value: 100},
		{Entity: testdb.Entity{Token: "other-token", Key: "a", Service: "svc-a"}, Name: "load", Time: baseSec, Value: 100},
	}
	testdb.InsertSums(t, conn, points...)
	testdb.InsertGauges(t, conn, points...)

	testdb.InsertHistograms(t, conn,
		// Only the latest data point of each time series is used
		testdb.MetricPoint{Entity: a1, Name: "load", Time: baseSec, Count: 2, Sum: 15, BucketCounts: []uint64{1, 1, 0}, ExplicitBounds: []float64{10, 20}},
		testdb.MetricPoint{Entity: a1, Name: "load", Time: baseSec + 1, Count: 6, Sum: 60, BucketCounts: []uint64{1, 2, 3}, ExplicitBounds: []float64{10, 20}},
		testdb.MetricPoint{Entity: a2, Name: "load", Time: baseSec, Count: 3, Sum: 30, BucketCounts: []uint64{1, 1, 1}, ExplicitBounds: []float64{10, 20}},
		testdb.MetricPoint{Entity: b1, Name: "load", Time: baseSec, Count: 1, Sum: 5, BucketCounts: []uint64{1, 0, 0}, ExplicitBounds: []float64{10, 20}},
	)

	return Repository{Conn: conn}
}

func TestFindSumMetricValues(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	// The latest value of each time series within a bin is aggregated
	tests := map[string]struct {
		req  MetricValuesRequest
		want []SumMetricPoint
	}{
		"sum":           {MetricValuesRequest{Aggregation: AggregationSum}, []SumMetricPoint{{30, milli(0)}, {9, milli(15)}}},
		"average":       {MetricValuesRequest{Aggregation: AggregationAverage}, []SumMetricPoint{{10, milli(0)}, {9, milli(15)}}},
		"minimum":       {MetricValuesRequest{Aggregation: AggregationMinimum}, []SumMetricPoint{{3, milli(0)}, {9, milli(15)}}},
		"maximum":       {MetricValuesRequest{Aggregation: AggregationMaximum}, []SumMetricPoint{{20, milli(0)}, {9, milli(15)}}},
		"service":       {MetricValuesRequest{Aggregation: AggregationSum, ServiceName: "svc-a"}, []SumMetricPoint{{10, milli(0)}, {9, milli(15)}}},
		"telemetry key": {MetricValuesRequest{Aggregation: AggregationSum, TelemetryKey: "b"}, []SumMetricPoint{{20, milli(0)}}},
		"larger window": {MetricValuesRequest{Aggregation: AggregationSum, Window: Window4H}, []SumMetricPoint{{32, milli(0)}}},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			test.req.Name = "load"

			vals, err := repo.findSumMetricValues(ctx, testdb.Token, test.req)
			if err != nil {
				t.Fatal(err)
			}

			want := SumMetricValues{
				Points:         test.want,
				StartUnixMilli: test.want[0].TimeUnixMilli,
				EndUnixMilli:   test.want[len(test.want)-1].TimeUnixMilli,
			}
			if !reflect.DeepEqual(vals, want) {
				t.Errorf("got %+v, want %+v", vals, want)
			}
		})
	}

	t.Run("is empty for unknown metric", func(t *testing.T) {
		vals, err := repo.findSumMetricValues(ctx, testdb.Token, MetricValuesRequest{Name: "unknown"})
		if err != nil {
			t.Fatal(err)
		}
		if vals.Points == nil || len(vals.Points) != 0 {
			t.Errorf("got %+v, want no points", vals)
		}
	})
}

func TestFindGaugeMetricValues(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	// All values within a bin are aggregated
	tests := map[string]struct {
		req  MetricValuesRequest
		want []GaugeMetricPoint
	}{
		"sum":           {MetricValuesRequest{Aggregation: AggregationSum}, []GaugeMetricPoint{{35, milli(0)}, {9, milli(15)}}},
		"average":       {MetricValuesRequest{Aggregation: AggregationAverage}, []GaugeMetricPoint{{8.75, milli(0)}, {9, milli(15)}}},
		"minimum":       {MetricValuesRequest{Aggregation: AggregationMinimum}, []GaugeMetricPoint{{3, milli(0)}, {9, milli(15)}}},
		"maximum":       {MetricValuesRequest{Aggregation: AggregationMaximum}, []GaugeMetricPoint{{20, milli(0)}, {9, milli(15)}}},
		"service":       {MetricValuesRequest{Aggregation: AggregationSum, ServiceName: "svc-a"}, []GaugeMetricPoint{{15, milli(0)}, {9, milli(15)}}},
		"telemetry key": {MetricValuesRequest{Aggregation: AggregationSum, TelemetryKey: "b"}, []GaugeMetricPoint{{20, milli(0)}}},
		"larger window": {MetricValuesRequest{Aggregation: AggregationSum, Window: Window24H}, []GaugeMetricPoint{{44, milli(0)}}},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			test.req.Name = "load"

			vals, err := repo.findGaugeMetricValues(ctx, testdb.Token, test.req)
			if err != nil {
				t.Fatal(err)
			}

			want := GaugeMetricValues{
				Points:         test.want,
				StartUnixMilli: test.want[0].TimeUnixMilli,
				EndUnixMilli:   test.want[len(test.want)-1].TimeUnixMilli,
			}
			if !reflect.DeepEqual(vals, want) {
				t.Errorf("got %+v, want %+v", vals, want)
			}
		})
	}
}

func TestFindHistogramMetricValue(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	bucket := func(bound float64, count uint64) HistogramMetricPoint {
		return HistogramMetricPoint{Bound: ptr(bound), Count: count}
	}

	tests := map[string]struct {
		req  MetricValuesRequest
		want HistogramMetricValues
	}{
		"all time series": {MetricValuesRequest{}, HistogramMetricValues{
			Points: []HistogramMetricPoint{bucket(10, 3), bucket(20, 3), {Count: 4}}, Sum: 95, Count: 10,
		}},
		"service": {MetricValuesRequest{ServiceName: "svc-a"}, HistogramMetricValues{
			Points: []HistogramMetricPoint{bucket(10, 2), bucket(20, 3), {Count: 4}}, Sum: 90, Count: 9,
		}},
		"telemetry key": {MetricValuesRequest{TelemetryKey: "b"}, HistogramMetricValues{
			Points: []HistogramMetricPoint{bucket(10, 1), bucket(20, 0), {Count: 0}}, Sum: 5, Count: 1,
		}},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			test.req.Name = "load"

			vals, err := repo.findHistogramMetricValue(ctx, testdb.Token, test.req)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(vals, test.want) {
				t.Errorf("got %+v, want %+v", vals, test.want)
			}
		})
	}

	t.Run("is empty for unknown metric", func(t *testing.T) {
		vals, err := repo.findHistogramMetricValue(ctx, testdb.Token, MetricValuesRequest{Name: "unknown"})
		if err != nil {
			t.Fatal(err)
		}
		if len(vals.Points) != 0 || vals.Count != 0 {
			t.Errorf("got %+v, want no points", vals)
		}
	})
}
