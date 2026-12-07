package timestamp

import (
	"reflect"
	"testing"
)

func TestAddCountsSetsCountsOfTheBucket(t *testing.T) {
	ts := []Timestamp{
		{FromUnixNano: 10, ToUnixNano: 20, SpanCount: 3},
		{FromUnixNano: 20, ToUnixNano: 30, SpanCount: 1},
	}

	addCounts(
		ts,
		[]logCountsRow{{Bucket: 20, LogCount: 7, ErrorLogCount: 2}, {Bucket: 40, LogCount: 9}},
		[]metricCountsRow{{Bucket: 10, MetricCount: 2, MetricDataPointCount: 12}},
	)

	want := []Timestamp{
		{FromUnixNano: 10, ToUnixNano: 20, SpanCount: 3, MetricCount: 2, MetricDataPointCount: 12},
		{FromUnixNano: 20, ToUnixNano: 30, SpanCount: 1, LogCount: 7, ErrorLogCount: 2},
	}
	if !reflect.DeepEqual(ts, want) {
		t.Errorf("got %+v, want %+v", ts, want)
	}
}
