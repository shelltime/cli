package daemon

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	collogsv1 "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collmetricsv1 "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1 "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestAICodeOtelHTTPServer_GrokBuildProtobufAndGzipJSON(t *testing.T) {
	var mu sync.Mutex
	var received []model.AICodeOtelRequest

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		var req model.AICodeOtelRequest
		require.NoError(t, json.Unmarshal(body, &req))
		mu.Lock()
		received = append(received, req)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"eventsProcessed":1,"metricsProcessed":1}`))
	}))
	defer backend.Close()

	cfg := model.ShellTimeConfig{
		Token:       "test-token",
		APIEndpoint: backend.URL,
	}
	processor := NewAICodeOtelProcessor(cfg)
	srv := NewAICodeOtelHTTPServer(0, processor)
	require.NoError(t, srv.Start())
	defer srv.Stop()

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	baseURL := "http://" + srv.Addr()
	nowNs := uint64(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC).UnixNano())

	// 1. POST /v1/logs as application/x-protobuf (Grok Build default http/protobuf)
	logReq := &collogsv1.ExportLogsServiceRequest{
		ResourceLogs: []*logsv1.ResourceLogs{{
			Resource: &resourcev1.Resource{
				Attributes: []*commonv1.KeyValue{
					{Key: "service.name", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "grok-cli"}}},
					{Key: "client.version", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "1.0.5"}}},
					{Key: "app.entrypoint", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "cli"}}},
				},
			},
			ScopeLogs: []*logsv1.ScopeLogs{{
				Scope: &commonv1.InstrumentationScope{Name: "ai.xai.grok_code"},
				LogRecords: []*logsv1.LogRecord{{
					TimeUnixNano: nowNs,
					Attributes: []*commonv1.KeyValue{
						{Key: "event.name", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "grok_code.api_request"}}},
						{Key: "session.id", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "grok-s1"}}},
						{Key: "model", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "grok-4.7"}}},
						{Key: "input_tokens", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_IntValue{IntValue: 800}}},
						{Key: "output_tokens", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_IntValue{IntValue: 200}}},
						{Key: "reasoning_tokens", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_IntValue{IntValue: 120}}},
						{Key: "cache_read_tokens", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_IntValue{IntValue: 300}}},
						{Key: "duration_ms", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_IntValue{IntValue: 1450}}},
					},
				}},
			}},
		}},
	}
	pbBytes, err := proto.Marshal(logReq)
	require.NoError(t, err)

	resp, err := client.Post(baseURL+"/v1/logs", "application/x-protobuf", bytes.NewReader(pbBytes))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/x-protobuf", resp.Header.Get("Content-Type"))
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	// 2. POST /v1/metrics as gzip-compressed application/json with cache_read token normalization
	metricReq := &collmetricsv1.ExportMetricsServiceRequest{
		ResourceMetrics: []*metricsv1.ResourceMetrics{{
			Resource: &resourcev1.Resource{
				Attributes: []*commonv1.KeyValue{
					{Key: "service.name", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "grok-cli"}}},
				},
			},
			ScopeMetrics: []*metricsv1.ScopeMetrics{{
				Scope: &commonv1.InstrumentationScope{Name: "ai.xai.grok_code"},
				Metrics: []*metricsv1.Metric{{
					Name: "grok_code.token.usage",
					Data: &metricsv1.Metric_Sum{
						Sum: &metricsv1.Sum{
							AggregationTemporality: metricsv1.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
							DataPoints: []*metricsv1.NumberDataPoint{{
								TimeUnixNano: nowNs,
								Value:        &metricsv1.NumberDataPoint_AsInt{AsInt: 300},
								Attributes: []*commonv1.KeyValue{
									{Key: "session.id", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "grok-s1"}}},
									{Key: "model", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "grok-4.7"}}},
									{Key: "type", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "cache_read"}}},
								},
							}},
						},
					},
				}},
			}},
		}},
	}
	jsonBytes, err := protojson.Marshal(metricReq)
	require.NoError(t, err)
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	_, err = gz.Write(jsonBytes)
	require.NoError(t, err)
	require.NoError(t, gz.Close())

	httpReq, err := http.NewRequest(http.MethodPost, baseURL+"/v1/metrics", &gzBuf)
	require.NoError(t, err)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Content-Encoding", "gzip")
	resp, err = client.Do(httpReq)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	// 3. Method not allowed / unsupported media type checks
	getResp, err := client.Get(baseURL + "/v1/logs")
	require.NoError(t, err)
	assert.Equal(t, http.StatusMethodNotAllowed, getResp.StatusCode)
	_, _ = io.Copy(io.Discard, getResp.Body)
	_ = getResp.Body.Close()

	badCTResp, err := client.Post(baseURL+"/v1/logs", "text/plain", bytes.NewReader([]byte("nope")))
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnsupportedMediaType, badCTResp.StatusCode)
	_, _ = io.Copy(io.Discard, badCTResp.Body)
	_ = badCTResp.Body.Close()

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, received, 2)

	// Verify log payload
	assert.Equal(t, model.AICodeOtelSourceGrokBuild, received[0].Source)
	require.Len(t, received[0].Events, 1)
	ev := received[0].Events[0]
	assert.Equal(t, model.AICodeEventApiRequest, ev.EventType)
	assert.Equal(t, "grok-s1", ev.SessionID)
	assert.Equal(t, "grok-4.7", ev.Model)
	assert.Equal(t, "1.0.5", ev.AppVersion)
	assert.Equal(t, "cli", ev.Entrypoint)
	require.NotNil(t, ev.InputTokens)
	// 800 less 300 cache reads
	assert.Equal(t, 500, *ev.InputTokens)
	require.NotNil(t, ev.ReasoningTokens)
	assert.Equal(t, 120, *ev.ReasoningTokens)
	require.NotNil(t, ev.CacheReadTokens)
	assert.Equal(t, 300, *ev.CacheReadTokens)

	// Verify metric payload with cache_read -> cacheRead normalization
	assert.Equal(t, model.AICodeOtelSourceGrokBuild, received[1].Source)
	require.Len(t, received[1].Metrics, 1)
	m := received[1].Metrics[0]
	assert.Equal(t, model.AICodeMetricTokenUsage, m.MetricType)
	assert.Equal(t, model.AICodeTokenTypeCacheRead, m.TokenType)
	assert.Equal(t, float64(300), m.Value)
}

func TestAICodeOtelHTTPServer_RejectsBadRequestsAndServesTraces(t *testing.T) {
	processor := NewAICodeOtelProcessor(model.ShellTimeConfig{Token: "test-token", APIEndpoint: "http://127.0.0.1:1"})
	srv := NewAICodeOtelHTTPServer(0, processor)
	assert.Empty(t, srv.Addr())
	require.NoError(t, srv.Start())
	defer srv.Stop()
	require.NotEmpty(t, srv.Addr())

	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	baseURL := "http://" + srv.Addr()

	badGzip, err := http.NewRequest(http.MethodPost, baseURL+"/v1/logs", bytes.NewReader([]byte("not-gzip")))
	require.NoError(t, err)
	badGzip.Header.Set("Content-Type", "application/x-protobuf")
	badGzip.Header.Set("Content-Encoding", "gzip")
	resp, err := client.Do(badGzip)
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	badEnc, err := http.NewRequest(http.MethodPost, baseURL+"/v1/metrics", bytes.NewReader([]byte("{}")))
	require.NoError(t, err)
	badEnc.Header.Set("Content-Type", "application/json")
	badEnc.Header.Set("Content-Encoding", "br")
	resp, err = client.Do(badEnc)
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnsupportedMediaType, resp.StatusCode)
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	badJSON, err := client.Post(baseURL+"/v1/logs", "application/json", bytes.NewReader([]byte("{")))
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, badJSON.StatusCode)
	_, _ = io.Copy(io.Discard, badJSON.Body)
	_ = badJSON.Body.Close()

	badProto, err := client.Post(baseURL+"/v1/metrics", "application/x-protobuf", bytes.NewReader([]byte("nope")))
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, badProto.StatusCode)
	_, _ = io.Copy(io.Discard, badProto.Body)
	_ = badProto.Body.Close()

	getResp, err := client.Get(baseURL + "/v1/logs")
	require.NoError(t, err)
	assert.Equal(t, http.StatusMethodNotAllowed, getResp.StatusCode)
	_, _ = io.Copy(io.Discard, getResp.Body)
	_ = getResp.Body.Close()

	badType, err := client.Post(baseURL+"/v1/logs", "text/plain", bytes.NewReader([]byte("nope")))
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnsupportedMediaType, badType.StatusCode)
	_, _ = io.Copy(io.Discard, badType.Body)
	_ = badType.Body.Close()

	traceResp, err := client.Post(baseURL+"/v1/traces", "application/json", bytes.NewReader([]byte(`{}`)))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, traceResp.StatusCode)
	_, _ = io.Copy(io.Discard, traceResp.Body)
	_ = traceResp.Body.Close()

	fromPage, err := http.NewRequest(http.MethodPost, baseURL+"/v1/logs", http.NoBody)
	require.NoError(t, err)
	fromPage.Header.Set("Origin", "https://example.com")
	resp, err = client.Do(fromPage)
	require.NoError(t, err)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode, "a web page can't write usage")
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	busy := NewAICodeOtelHTTPServer(0, processor)
	require.NoError(t, busy.Start())
	defer busy.Stop()
	_, port, err := net.SplitHostPort(busy.Addr())
	require.NoError(t, err)
	var n int
	_, err = fmt.Sscanf(port, "%d", &n)
	require.NoError(t, err)
	conflict := NewAICodeOtelHTTPServer(n, processor)
	require.Error(t, conflict.Start())
}
