package function

import (
	"context"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/ExplorViz/telemetry-service/internal/instrumentation"
)

type Repository struct {
	Conn driver.Conn
}

// findCommFunctions searches the database for any function calls underlying the communication between a source and target visualization object.
// The searched time interval can be further restricted using fromUnixNano (inclusive) and toUnixNano (inclusive). To restrict search for spans
// to those associated with a specific commit, the commitHash value can be used. If left empty, then the search is explicitly restricted to spans
// that have no associated commit.
func (r Repository) findCommFunctions(
	ctx context.Context, landscapeToken string, freqs []funcRequest, fromUnixNano uint64, toUnixNano uint64, commitHash string,
) ([]FunctionCall, error) {

	comms := make([]clickhouse.GroupSet, len(freqs))
	for i, freq := range freqs {
		// The pairs keep their requested direction, as a function call is forward
		// if its calling and called entity match the source and target of a pair.
		comms[i] = clickhouse.GroupSet{Value: []any{freq.SourceTelemetryKey, freq.TargetTelemetryKey}}
	}

	queryParams := []any{
		clickhouse.Named("landscapeToken", landscapeToken),
		clickhouse.Named("comms", comms),
		clickhouse.Named("from", fromUnixNano),
		clickhouse.Named("to", toUnixNano),
		clickhouse.Named("commit", commitHash),
	}

	query := `
		SELECT
			c.ExplorvizEntityId AS ID,
			c.ExplorvizFuncName AS FuncName,
			(p.ExplorvizTelemetryKey, c.ExplorvizTelemetryKey) IN (@comms) AS IsForward,
			count() AS CallCount,
			sum(Duration) AS ExecutionTime
		FROM otel_traces c
		INNER JOIN otel_traces p
			ON c.ParentSpanId = p.SpanId
			AND c.ExplorvizTokenId = p.ExplorvizTokenId
		WHERE
			c.ExplorvizTokenId = @landscapeToken
			AND (
				(c.ExplorvizTelemetryKey, p.ExplorvizTelemetryKey) IN (@comms)
				OR (p.ExplorvizTelemetryKey, c.ExplorvizTelemetryKey) IN (@comms)
			)
			AND c.Timestamp_ns >= @from
			AND c.Timestamp_ns <= @to
			AND c.SpanAttributes['vcs.ref.head.revision'] = @commit
		GROUP BY c.ExplorvizEntityId, c.ExplorvizTelemetryKey, p.ExplorvizTelemetryKey, c.ExplorvizFuncName;
	`

	fns := []FunctionCall{}

	span := instrumentation.StartClickHouseSpan(ctx, "SELECT otel_traces otel_traces", query, queryParams)
	defer span.End()

	err := r.Conn.Select(ctx, &fns, query, queryParams...)
	if err != nil {
		return []FunctionCall{}, err
	}

	return fns, nil
}
