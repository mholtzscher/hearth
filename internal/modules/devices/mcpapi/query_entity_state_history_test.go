package mcpapi //nolint:testpackage // Exercise registered MCP decoding and result validation.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func TestQueryEntityStateHistoryTool(t *testing.T) {
	t.Parallel()
	view := apiEntityWithState(&devices.State{Value: []byte(`{"active":true,"x":1000,"y":5000}`)})
	view.Entity.TypeID = devices.EntityTypeColorxyV1
	view.Entity.Support = []byte(`{}`)
	from := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	want := devices.HistoryQuery{
		EntityID: apiEntityID,
		Range:    devices.HistoryRange{From: from, To: from.Add(time.Hour)},
		Field:    "/x",
		Metrics: map[string]devices.HistoryMetric{
			"min":  devices.HistoryMinimum{},
			"mean": devices.HistorySampleMean{},
		},
		Nulls:  devices.HistoryNullGap,
		Bucket: &devices.HistoryBucket{Duration: 30 * time.Minute, Alignment: "range_start"},
	}
	var queries []devices.HistoryQuery
	stub := &stubDevices{
		getEntity: func(context.Context, devices.EntityID) (devices.EntityWithState, error) { return view, nil },
		queryHistory: func(_ context.Context, q devices.HistoryQuery) (devices.HistoryQueryResult, error) {
			queries = append(queries, q)
			metrics := devices.HistoryMetricValues{"min": json.RawMessage("1000"), "mean": json.RawMessage("1500")}
			answer := devices.HistoryQueryResult{EntityID: q.EntityID, Range: q.Range}
			if q.Bucket == nil {
				answer.Data = devices.HistorySummaryResult{Metrics: metrics}
			} else {
				mid := from.Add(30 * time.Minute)
				gap := devices.HistoryMetricValues{"min": json.RawMessage("null"), "mean": json.RawMessage("null")}
				answer.Data = devices.HistoryBucketedSummaryResult{
					Bucket: *q.Bucket,
					Buckets: []devices.HistorySummaryBucket{
						{Range: devices.HistoryRange{From: from, To: mid}, Metrics: metrics},
						{Range: devices.HistoryRange{From: mid, To: q.Range.To}, Metrics: gap},
					},
				}
			}
			return answer, nil
		},
	}
	server := mcptools.New(mcptools.Config{Name: "test", Version: "1"})
	Register(server, stub, testPresenter())
	base := `{"entity_id":"` + string(
		apiEntityID,
	) + `","range":{"from":"2026-11-01T09:00:00Z","to":"2026-11-01T10:00:00Z"},"select_field":"/x","result":{"kind":"summary","nulls":"gap","metrics":{"min":{"operation":"min"},"mean":{"operation":"sample_mean"}}}}`
	bucketed := strings.Replace(
		base,
		`"metrics":{`,
		`"bucket":{"duration":"30m","alignment":"range_start"},"metrics":{`,
		1,
	)
	for _, tc := range []struct{ args, min, mean, unit string }{
		{bucketed, "0.1", "0.15", "1"},
		{strings.TrimSuffix(bucketed, "}") + `,"units":"canonical"}`, "1000", "1500", "10*-4"},
	} {
		result := callWire(t, server.HTTPHandler(), "query_entity_state_history", tc.args)
		require.False(t, result.IsError, string(result.Structured))
		var got historyResult
		require.NoError(t, json.Unmarshal(result.Structured, &got))
		require.Equal(t, tc.unit, got.Quantity.Unit)
		require.Equal(t, historyCoverage{Basis: "retained_observations", Completeness: "unverified"}, got.Coverage)
		require.Equal(t, historyRange{From: "2026-11-01T09:00:00Z", To: "2026-11-01T10:00:00Z"}, got.Range)
		require.Equal(t, &historyBucket{Duration: "30m0s", Alignment: "range_start"}, got.Bucket)
		require.Equal(t, &[]historyResultBucket{
			{
				Range:   historyRange{From: "2026-11-01T09:00:00Z", To: "2026-11-01T09:30:00Z"},
				Metrics: map[string]json.RawMessage{"min": json.RawMessage(tc.min), "mean": json.RawMessage(tc.mean)},
			},
			{
				Range:   historyRange{From: "2026-11-01T09:30:00Z", To: "2026-11-01T10:00:00Z"},
				Metrics: map[string]json.RawMessage{"min": json.RawMessage("null"), "mean": json.RawMessage("null")},
			},
		}, got.Buckets)
	}
	require.Equal(t, []devices.HistoryQuery{want, want}, queries)
	want.Bucket = nil
	summary := callWire(t, server.HTTPHandler(), "query_entity_state_history", base)
	require.False(t, summary.IsError)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(summary.Structured, &fields))
	require.JSONEq(t, `{"min":0.1,"mean":0.15}`, string(fields["metrics"]))
	require.NotContains(t, fields, "bucket")
	require.NotContains(t, fields, "buckets")
	require.Len(t, queries, 3)
	require.Equal(t, want, queries[2])
	for _, args := range []string{
		strings.Replace(base, `"nulls":"gap"`, `"nulls":null`, 1),
		strings.Replace(base, `"operation":"min"`, `"Operation":"min"`, 1),
		strings.Replace(base, `"select_field":"/x"`, `"select_field":"/x","extra":"private_sentinel"`, 1),
		strings.Replace(base, `"metrics":{`, `"bucket":null,"metrics":{`, 1),
	} {
		result := callWire(t, server.HTTPHandler(), "query_entity_state_history", args)
		require.True(t, result.IsError)
		require.NotContains(t, string(result.Structured), "private_sentinel")
	}
	require.Len(t, queries, 3)
}

func TestQueryEntityStateHistoryFailureMapping(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		code string
	}{
		{devices.ErrEntityNotFound, "entity_not_found"},
		{&devices.HistoryQueryError{Code: "invalid_query"}, "invalid_query"},
		{&devices.HistoryQueryError{Code: "query_limit"}, "query_limit"},
		{&devices.HistoryQueryError{Code: "value_type"}, "value_type"},
		{&devices.HistoryQueryError{Code: "unsupported_source"}, "unsupported_source"},
		{context.Canceled, "internal_error"},
		{errors.New("private_sentinel"), "internal_error"},
	} {
		stub := &stubDevices{
			queryHistory: func(context.Context, devices.HistoryQuery) (devices.HistoryQueryResult, error) {
				return devices.HistoryQueryResult{}, tc.err
			},
		}
		server := mcptools.New(mcptools.Config{Name: "test", Version: "1"})
		Register(server, stub, testPresenter())
		args := `{"entity_id":"` + string(
			apiEntityID,
		) + `","range":{"from":"2026-11-01T09:00:00Z","to":"2026-11-01T10:00:00Z"},"select_field":"/x","result":{"kind":"summary","metrics":{"min":{"operation":"min"}}}}`
		result := callWire(t, server.HTTPHandler(), "query_entity_state_history", args)
		require.Equal(t, tc.code, failureOf(t, result).Code)
		require.NotContains(t, string(result.Structured), "private_sentinel")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := historyFailure(ctx, context.Canceled)
	var failure *mcptools.ToolError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "query_canceled", failure.Code)
}

func TestQueryEntityStateHistoryLimitIncludesQuantity(t *testing.T) {
	t.Parallel()
	view := apiEntityWithState(nil)
	view.Entity.TypeID = devices.EntityTypeColorxyV1
	view.Entity.Support = []byte(`{}`)
	const bucketCount = 6
	stub := &stubDevices{
		getEntity: func(context.Context, devices.EntityID) (devices.EntityWithState, error) { return view, nil },
		queryHistory: func(_ context.Context, q devices.HistoryQuery) (devices.HistoryQueryResult, error) {
			metrics := devices.HistoryMetricValues{}
			for name := range q.Metrics {
				metrics[name] = json.RawMessage("1")
			}
			data := devices.HistoryBucketedSummaryResult{Bucket: *q.Bucket}
			for from := q.Range.From; from.Before(q.Range.To); from = from.Add(10 * time.Minute) {
				data.Buckets = append(data.Buckets, devices.HistorySummaryBucket{
					Range:   devices.HistoryRange{From: from, To: from.Add(10 * time.Minute)},
					Metrics: metrics,
				})
			}
			return devices.HistoryQueryResult{EntityID: q.EntityID, Range: q.Range, Data: data}, nil
		},
	}
	server := mcptools.New(mcptools.Config{Name: "test", Version: "1"})
	Register(server, stub, testPresenter())
	query := func(size int) wireResult {
		t.Helper()
		args := `{"entity_id":"` + string(apiEntityID) + `",` +
			`"range":{"from":"2026-11-01T09:00:00Z","to":"2026-11-01T10:00:00Z"},` +
			`"select_field":"/x","result":{"kind":"summary","bucket":{"duration":"10m","alignment":"range_start"},` +
			`"metrics":{"` + strings.Repeat("a", size) + `":{"operation":"min"}}}}`
		require.Less(t, len(args), devices.HistoryMaxRequestBytes)
		return callWire(t, server.HTTPHandler(), "query_entity_state_history", args)
	}

	// Each extra byte in the requested label adds one byte per bucket to the response.
	probe := query(1)
	require.False(t, probe.IsError)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(probe.Structured, &fields))
	require.Contains(t, fields, "quantity")
	delete(fields, "quantity")
	withoutQuantity, err := json.Marshal(fields)
	require.NoError(t, err)
	padding := (devices.HistoryMaxResultBytes - len(probe.Structured)) / bucketCount
	fitting := query(1 + padding)
	require.False(t, fitting.IsError)
	require.Len(t, fitting.Structured, len(probe.Structured)+padding*bucketCount)
	require.LessOrEqual(t, len(fitting.Structured), devices.HistoryMaxResultBytes)
	require.Greater(t, len(fitting.Structured)+bucketCount, devices.HistoryMaxResultBytes)
	require.Less(t, len(withoutQuantity)+(padding+1)*bucketCount, devices.HistoryMaxResultBytes)
	require.Equal(t, "query_limit", failureOf(t, query(2+padding)).Code)
}

func TestQueryEntityStateHistoryRejectsOversizedArguments(t *testing.T) {
	t.Parallel()
	stub := &stubDevices{queryHistory: func(context.Context, devices.HistoryQuery) (devices.HistoryQueryResult, error) {
		t.Error("oversized arguments reached history service")
		return devices.HistoryQueryResult{}, errors.New("unexpected history query")
	}}
	server := mcptools.New(mcptools.Config{Name: "test", Version: "1"})
	Register(server, stub, testPresenter())
	args := `{"entity_id":"` + string(
		apiEntityID,
	) + `","range":{"from":"2026-11-01T09:00:00Z","to":"2026-11-01T10:00:00Z"},"select_field":"","result":{"kind":"summary","metrics":{"` + strings.Repeat(
		"a",
		devices.HistoryMaxRequestBytes,
	) + `":{"operation":"min"}}}}`
	result := callWire(t, server.HTTPHandler(), "query_entity_state_history", args)
	require.True(t, result.IsError)
	require.Contains(t, string(result.Structured), `"invalid_request"`)
}
