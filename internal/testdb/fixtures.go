package testdb

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/column"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// Entity describes the origin of a piece of telemetry using the attributes that ExplorViz attaches to it.
// Fields that are left empty do not result in an attribute.
type Entity struct {
	// Landscape token, which defaults to [Token].
	Token string

	// Telemetry lookup key of the entity.
	Key string

	// Name of the service as determined by ExplorViz.
	Service string

	// Git commit identifier.
	Commit string

	// Any additional attributes.
	Attributes map[string]string
}

func (e Entity) attributes() map[string]string {
	attribs := map[string]string{"explorviz.token.id": Token}
	if e.Token != "" {
		attribs["explorviz.token.id"] = e.Token
	}
	if e.Key != "" {
		attribs["explorviz.entity.telemetrykey"] = e.Key
	}
	if e.Service != "" {
		attribs["explorviz.service.name"] = e.Service
	}
	if e.Commit != "" {
		attribs["vcs.ref.head.revision"] = e.Commit
	}
	maps.Copy(attribs, e.Attributes)
	return attribs
}

// A sortedMap is the value of a Map column whose entries are ordered by key. ClickHouse considers maps with
// the same entries in a different order to be different values, so the attributes of a time series would
// otherwise not identify it.
type sortedMap struct {
	keys   []string
	values map[string]string
	next   int
}

func sorted(m map[string]string) *sortedMap {
	return &sortedMap{keys: slices.Sorted(maps.Keys(m)), values: m}
}

func (m *sortedMap) Put(key any, value any) {
	m.keys = append(m.keys, key.(string))
	m.values[key.(string)] = value.(string)
}

func (m *sortedMap) Iterator() column.MapIterator {
	return &sortedMap{keys: m.keys, values: m.values}
}

func (m *sortedMap) Next() bool {
	m.next++
	return m.next <= len(m.keys)
}

func (m *sortedMap) Key() any {
	return m.keys[m.next-1]
}

func (m *sortedMap) Value() any {
	return m.values[m.keys[m.next-1]]
}

// A Span is a row of the otel_traces table.
type Span struct {
	Entity

	// Start time in nanoseconds since Unix epoch.
	Start int64

	// Duration in nanoseconds.
	Duration uint64

	TraceID  string
	SpanID   string
	ParentID string
	Name     string
	Kind     string

	// Name of the function that the span represents and the identifier of its entity.
	FuncName string
	EntityID string

	// Service name as reported by the resource.
	ResourceService    string
	ResourceAttributes map[string]string

	StatusCode string
}

// InsertSpans adds the spans to the otel_traces table.
func InsertSpans(t *testing.T, conn driver.Conn, spans ...Span) {
	t.Helper()

	insert(t, conn, `INSERT INTO otel_traces (
		Timestamp, TraceId, SpanId, ParentSpanId, SpanName, SpanKind, ServiceName,
		ResourceAttributes, SpanAttributes, Duration, StatusCode
	)`, len(spans), func(i int) []any {
		s := spans[i]

		attribs := s.attributes()
		if s.FuncName != "" {
			attribs["explorviz.code.function.name"] = s.FuncName
		}
		if s.EntityID != "" {
			attribs["explorviz.entity.id"] = s.EntityID
		}

		return []any{
			time.Unix(0, s.Start), s.TraceID, s.SpanID, s.ParentID, s.Name, s.Kind, s.ResourceService,
			sorted(s.ResourceAttributes), sorted(attribs), s.Duration, s.StatusCode,
		}
	})
}

// A Log is a row of the otel_logs table.
type Log struct {
	Entity

	// Time in nanoseconds since Unix epoch.
	Time int64

	ID           string
	Body         string
	Severity     uint8
	SeverityText string
	TraceID      string
	SpanID       string

	ResourceAttributes map[string]string
}

// InsertLogs adds the logs to the otel_logs table.
func InsertLogs(t *testing.T, conn driver.Conn, logs ...Log) {
	t.Helper()

	insert(t, conn, `INSERT INTO otel_logs (
		Timestamp, LogId, Body, SeverityNumber, SeverityText, TraceId, SpanId, ResourceAttributes, LogAttributes
	)`, len(logs), func(i int) []any {
		l := logs[i]
		return []any{
			time.Unix(0, l.Time), l.ID, l.Body, l.Severity, l.SeverityText, l.TraceID, l.SpanID,
			sorted(l.ResourceAttributes), sorted(l.attributes()),
		}
	})
}

// A MetricPoint is a data point of a metric. It is a row of one of the otel_metrics tables.
type MetricPoint struct {
	Entity

	// Time in seconds since Unix epoch.
	Time int64

	Name        string
	Description string
	Unit        string

	// Service name as reported by the resource.
	ResourceService string

	// Value of a sum or gauge data point.
	Value float64

	// Values of a histogram data point.
	Count          uint64
	Sum            float64
	BucketCounts   []uint64
	ExplicitBounds []float64
}

func (p MetricPoint) commonValues() []any {
	return []any{time.Unix(p.Time, 0), p.Name, p.Description, p.Unit, p.ResourceService, sorted(p.attributes())}
}

const metricColumns = "TimeUnix, MetricName, MetricDescription, MetricUnit, ServiceName, Attributes"

// InsertSums adds the data points to the otel_metrics_sum table.
func InsertSums(t *testing.T, conn driver.Conn, points ...MetricPoint) {
	t.Helper()
	insertValues(t, conn, "otel_metrics_sum", points)
}

// InsertGauges adds the data points to the otel_metrics_gauge table.
func InsertGauges(t *testing.T, conn driver.Conn, points ...MetricPoint) {
	t.Helper()
	insertValues(t, conn, "otel_metrics_gauge", points)
}

func insertValues(t *testing.T, conn driver.Conn, table string, points []MetricPoint) {
	t.Helper()

	insert(t, conn, "INSERT INTO "+table+" ("+metricColumns+", Value)", len(points), func(i int) []any {
		return append(points[i].commonValues(), points[i].Value)
	})
}

// InsertHistograms adds the data points to the otel_metrics_histogram table.
func InsertHistograms(t *testing.T, conn driver.Conn, points ...MetricPoint) {
	t.Helper()

	insert(t, conn, "INSERT INTO otel_metrics_histogram ("+metricColumns+", Count, Sum, BucketCounts, ExplicitBounds)",
		len(points), func(i int) []any {
			p := points[i]
			return append(p.commonValues(), p.Count, p.Sum, p.BucketCounts, p.ExplicitBounds)
		})
}

// InsertExpHistograms adds the data points to the otel_metrics_exponential_histogram table.
func InsertExpHistograms(t *testing.T, conn driver.Conn, points ...MetricPoint) {
	t.Helper()

	insert(t, conn, "INSERT INTO otel_metrics_exponential_histogram ("+metricColumns+", Count, Sum)",
		len(points), func(i int) []any {
			return append(points[i].commonValues(), points[i].Count, points[i].Sum)
		})
}

// insert sends the given number of rows as a single batch.
func insert(t *testing.T, conn driver.Conn, query string, rows int, values func(i int) []any) {
	t.Helper()

	batch, err := conn.PrepareBatch(context.Background(), query)
	if err != nil {
		t.Fatalf("failed to prepare insert: %v", err)
	}

	for i := range rows {
		if err := batch.Append(values(i)...); err != nil {
			t.Fatalf("failed to add row %d: %v", i, err)
		}
	}

	if err := batch.Send(); err != nil {
		t.Fatalf("failed to insert rows: %v", err)
	}
}
