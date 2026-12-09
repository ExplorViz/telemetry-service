package catalog

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/ExplorViz/telemetry-service/internal/testdb"
)

// Time of the test telemetry in seconds since Unix epoch.
const baseSec = int64(1_700_000_010)

func ptr[T any](v T) *T {
	return &v
}

// newRepository returns a repository for a database with five metrics, one of which exists both as sum and as gauge.
func newRepository(t *testing.T) Repository {
	t.Helper()
	conn := testdb.Open(t)

	a := testdb.Entity{Key: "a", Service: "svc-a"}
	b := testdb.Entity{Key: "b", Service: "svc-b"}

	testdb.InsertSums(t, conn,
		testdb.MetricPoint{Entity: a, Name: "http.requests", Description: "Handled requests", Unit: "{request}", Time: baseSec},
		testdb.MetricPoint{Entity: b, Name: "http.requests", Description: "Handled requests", Unit: "{request}", Time: baseSec + 1},
		testdb.MetricPoint{Entity: testdb.Entity{Token: "other-token", Service: "svc-a"}, Name: "other.metric", Time: baseSec},
	)
	testdb.InsertGauges(t, conn,
		testdb.MetricPoint{Entity: a, Name: "http.requests", Description: "Active requests", Unit: "{request}", Time: baseSec},
		// Only the resource reports the service of this metric
		testdb.MetricPoint{
			Entity: testdb.Entity{Attributes: map[string]string{"pool": "heap"}},
			Name:   "jvm.memory", Description: "Used memory", Unit: "By", ResourceService: "svc-c", Time: baseSec,
		},
		// Metrics without a service are not part of the catalog
		testdb.MetricPoint{Name: "unknown.origin", Time: baseSec},
	)
	testdb.InsertHistograms(t, conn,
		testdb.MetricPoint{Entity: a, Name: "http.duration", Description: "Duration of requests", Unit: "ms", Time: baseSec, Count: 1},
	)
	testdb.InsertExpHistograms(t, conn,
		testdb.MetricPoint{Entity: b, Name: "db.rows", Description: "Returned rows", Unit: "{row}", Time: baseSec, Count: 1},
	)

	return Repository{Conn: conn}
}

// metricIDs returns the name and point kind of each metric.
func metricIDs(metrics []MetricsCatalogItem) []string {
	ids := make([]string, len(metrics))
	for i, metric := range metrics {
		ids[i] = metric.Name + ":" + metric.PointKind
	}
	return ids
}

func TestFindMetricsCatalog(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	ascending := []string{"db.rows:exp_histogram", "http.duration:histogram", "http.requests:gauge", "http.requests:sum", "jvm.memory:gauge"}
	descending := []string{"jvm.memory:gauge", "http.requests:gauge", "http.requests:sum", "http.duration:histogram", "db.rows:exp_histogram"}

	t.Run("describes metrics", func(t *testing.T) {
		metrics, err := repo.findMetricsCatalog(ctx, testdb.Token, MetricsSearchParams{PointKind: ptr("sum")})
		if err != nil {
			t.Fatal(err)
		}
		if len(metrics) != 1 {
			t.Fatalf("got %d metrics, want 1", len(metrics))
		}

		slices.Sort(metrics[0].Services)
		slices.Sort(metrics[0].Entities)
		want := MetricsCatalogItem{
			Name: "http.requests", Description: "Handled requests", Unit: "{request}", PointKind: "sum",
			Services: []string{"svc-a", "svc-b"}, Entities: []string{"a", "b"},
		}
		if !reflect.DeepEqual(metrics[0], want) {
			t.Errorf("got %+v, want %+v", metrics[0], want)
		}
	})

	orderings := map[string]struct {
		sortBy MetricsSorting
		want   []string
	}{
		"ascending name":  {SortNameAsc, ascending},
		"descending name": {SortNameDesc, descending},
	}

	for name, ordering := range orderings {
		t.Run("sorts by "+name, func(t *testing.T) {
			metrics, err := repo.findMetricsCatalog(ctx, testdb.Token, MetricsSearchParams{SortBy: ordering.sortBy})
			if err != nil {
				t.Fatal(err)
			}
			if got := metricIDs(metrics); !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})

		t.Run("pages by "+name, func(t *testing.T) {
			// A page ends between the two metrics that share a name
			params := MetricsSearchParams{SortBy: ordering.sortBy, Limit: ptr(uint64(3))}
			if ordering.sortBy == SortNameDesc {
				params.Limit = ptr(uint64(2))
			}

			var got []string
			for range len(ordering.want) + 1 {
				metrics, err := repo.findMetricsCatalog(ctx, testdb.Token, params)
				if err != nil {
					t.Fatal(err)
				}
				if len(metrics) == 0 {
					break
				}

				got = append(got, metricIDs(metrics)...)
				last := metrics[len(metrics)-1]
				params.Cursor = &MetricsSearchCursor{Name: last.Name, PointKind: last.PointKind}
			}

			if !slices.Equal(got, ordering.want) {
				t.Errorf("got %v, want %v", got, ordering.want)
			}
		})
	}

	filters := map[string]struct {
		params MetricsSearchParams
		want   []string
	}{
		"name":             {MetricsSearchParams{SearchString: ptr("http")}, []string{"http.duration:histogram", "http.requests:gauge", "http.requests:sum"}},
		"description":      {MetricsSearchParams{SearchString: ptr("rows"), IncludeDescription: true}, []string{"db.rows:exp_histogram"}},
		"name only":        {MetricsSearchParams{SearchString: ptr("returned")}, []string{}},
		"attribute keys":   {MetricsSearchParams{SearchString: ptr("pool"), IncludeAttributeKeys: true}, []string{"jvm.memory:gauge"}},
		"attribute values": {MetricsSearchParams{SearchString: ptr("heap"), IncludeAttributeValues: true}, []string{"jvm.memory:gauge"}},
		"point kind":       {MetricsSearchParams{PointKind: ptr("gauge")}, []string{"http.requests:gauge", "jvm.memory:gauge"}},
		"service":          {MetricsSearchParams{ServiceName: ptr("svc-b")}, []string{"db.rows:exp_histogram", "http.requests:sum"}},
		"resource service": {MetricsSearchParams{ServiceName: ptr("svc-c")}, []string{"jvm.memory:gauge"}},
		"telemetry key":    {MetricsSearchParams{TelemetryKey: ptr("a")}, []string{"http.duration:histogram", "http.requests:gauge", "http.requests:sum"}},
	}

	for name, filter := range filters {
		t.Run("filters by "+name, func(t *testing.T) {
			metrics, err := repo.findMetricsCatalog(ctx, testdb.Token, filter.params)
			if err != nil {
				t.Fatal(err)
			}
			if got := metricIDs(metrics); !slices.Equal(got, filter.want) {
				t.Errorf("got %v, want %v", got, filter.want)
			}
		})
	}

	t.Run("rejects unknown point kind", func(t *testing.T) {
		if _, err := repo.findMetricsCatalog(ctx, testdb.Token, MetricsSearchParams{PointKind: ptr("summary")}); err == nil {
			t.Error("expected error for unknown point kind")
		}
	})
}
