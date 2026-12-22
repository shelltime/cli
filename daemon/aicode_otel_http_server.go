package daemon

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	collogsv1 "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collmetricsv1 "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	colltracev1 "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// AICodeOtelHTTPServer receives OTLP/HTTP exports (http/protobuf and http/json) from AI coding
// CLIs that export over HTTP, such as Grok Build Terminal UI.
type AICodeOtelHTTPServer struct {
	port       int
	processor  *AICodeOtelProcessor
	httpServer *http.Server
	listener   net.Listener
}

// NewAICodeOtelHTTPServer creates an OTLP/HTTP server bound to localhost on the given port.
func NewAICodeOtelHTTPServer(port int, processor *AICodeOtelProcessor) *AICodeOtelHTTPServer {
	return &AICodeOtelHTTPServer{
		port:      port,
		processor: processor,
	}
}

// Addr returns the listening address once Start has succeeded, or "" before Start.
func (s *AICodeOtelHTTPServer) Addr() string {
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
}

// Start binds 127.0.0.1:<port> and starts serving /v1/logs, /v1/metrics, and /v1/traces.
func (s *AICodeOtelHTTPServer) Start() error {
	addr := fmt.Sprintf("127.0.0.1:%d", s.port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}
	s.listener = listener

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/logs", s.handleLogs)
	mux.HandleFunc("/v1/metrics", s.handleMetrics)
	mux.HandleFunc("/v1/traces", s.handleTraces)

	s.httpServer = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	slog.Info("AICodeOtel HTTP server starting", "addr", listener.Addr().String())
	go func() {
		if err := s.httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("AICodeOtel HTTP server error", "error", err)
		}
	}()

	return nil
}

// Stop gracefully shuts down the OTLP/HTTP server.
func (s *AICodeOtelHTTPServer) Stop() {
	if s.httpServer == nil {
		return
	}
	slog.Info("AICodeOtel HTTP server stopping")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.httpServer.Shutdown(ctx); err != nil {
		slog.Error("AICodeOtel HTTP server shutdown error", "error", err)
	}
}

func (s *AICodeOtelHTTPServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	var req collogsv1.ExportLogsServiceRequest
	format, ok := decodeOTLPRequest(w, r, &req)
	if !ok {
		return
	}
	resp, err := s.processor.ProcessLogs(r.Context(), &req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if resp == nil {
		resp = &collogsv1.ExportLogsServiceResponse{}
	}
	writeOTLPResponse(w, format, resp)
}

func (s *AICodeOtelHTTPServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	var req collmetricsv1.ExportMetricsServiceRequest
	format, ok := decodeOTLPRequest(w, r, &req)
	if !ok {
		return
	}
	resp, err := s.processor.ProcessMetrics(r.Context(), &req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if resp == nil {
		resp = &collmetricsv1.ExportMetricsServiceResponse{}
	}
	writeOTLPResponse(w, format, resp)
}

func (s *AICodeOtelHTTPServer) handleTraces(w http.ResponseWriter, r *http.Request) {
	var req colltracev1.ExportTraceServiceRequest
	format, ok := decodeOTLPRequest(w, r, &req)
	if !ok {
		return
	}
	resp, err := s.processor.ProcessTraces(r.Context(), &req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if resp == nil {
		resp = &colltracev1.ExportTraceServiceResponse{}
	}
	writeOTLPResponse(w, format, resp)
}

type otlpHTTPFormat int

const (
	otlpFormatProtobuf otlpHTTPFormat = iota
	otlpFormatJSON
)

func decodeOTLPRequest(w http.ResponseWriter, r *http.Request, msg proto.Message) (otlpHTTPFormat, bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return otlpFormatProtobuf, false
	}
	// A browser names the page a POST comes from; an exporter doesn't. Without this any web page
	// could write usage into the account.
	if r.Header.Get("Origin") != "" {
		http.Error(w, "requests from web pages are not allowed", http.StatusForbidden)
		return otlpFormatProtobuf, false
	}

	format, err := parseOTLPContentType(r.Header.Get("Content-Type"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
		return otlpFormatProtobuf, false
	}

	reader := io.Reader(r.Body)
	if enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding"))); enc != "" {
		if enc != "gzip" {
			http.Error(w, fmt.Sprintf("unsupported content-encoding: %s", enc), http.StatusUnsupportedMediaType)
			return format, false
		}
		gz, err := gzip.NewReader(io.LimitReader(r.Body, aiCodeOtelMaxRecvMsgSize+1))
		if err != nil {
			http.Error(w, "invalid gzip body", http.StatusBadRequest)
			return format, false
		}
		defer gz.Close()
		reader = gz
	}

	body, err := io.ReadAll(io.LimitReader(reader, aiCodeOtelMaxRecvMsgSize+1))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return format, false
	}
	if len(body) > aiCodeOtelMaxRecvMsgSize {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return format, false
	}

	switch format {
	case otlpFormatJSON:
		unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
		if err := unmarshaler.Unmarshal(body, msg); err != nil {
			http.Error(w, "invalid OTLP JSON payload", http.StatusBadRequest)
			return format, false
		}
	default:
		if err := proto.Unmarshal(body, msg); err != nil {
			http.Error(w, "invalid OTLP protobuf payload", http.StatusBadRequest)
			return format, false
		}
	}

	return format, true
}

func parseOTLPContentType(header string) (otlpHTTPFormat, error) {
	if strings.TrimSpace(header) == "" {
		return otlpFormatProtobuf, nil
	}
	mediaType, _, err := mime.ParseMediaType(header)
	if err != nil {
		return otlpFormatProtobuf, fmt.Errorf("invalid content-type: %w", err)
	}
	switch strings.ToLower(mediaType) {
	case "application/x-protobuf", "application/protobuf":
		return otlpFormatProtobuf, nil
	case "application/json":
		return otlpFormatJSON, nil
	default:
		return otlpFormatProtobuf, fmt.Errorf("unsupported content-type: %s", mediaType)
	}
}

func writeOTLPResponse(w http.ResponseWriter, format otlpHTTPFormat, msg proto.Message) {
	switch format {
	case otlpFormatJSON:
		payload, err := protojson.Marshal(msg)
		if err != nil {
			http.Error(w, "failed to encode response", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	default:
		payload, err := proto.Marshal(msg)
		if err != nil {
			http.Error(w, "failed to encode response", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}
}
