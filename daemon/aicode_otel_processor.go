package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/malamtime/cli/model"
	collogsv1 "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collmetricsv1 "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	colltracev1 "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1 "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// AICodeOtelProcessor handles OTEL data parsing and forwarding to the backend
type AICodeOtelProcessor struct {
	config   model.ShellTimeConfig
	endpoint model.Endpoint
	hostname string
	debug    bool
	// cloudSessionID is the Claude Code cloud session the daemon runs in (from its environment),
	// added to Claude Code records that don't carry one. Empty on a local machine.
	cloudSessionID string
	// repos finds the git repository of a record's working directory, so the server can group
	// sessions by repository rather than by folder. Nil adds no repository.
	repos *model.GitRepositoryResolver
	// dropRepository removes vcs.repository.url.full from every record, the agent's own too
	// (aiCodeOtel.sendRepository: false).
	dropRepository bool
	// grokCwds remembers the working directory of each Grok Build session (session id -> path).
	grokCwds     sync.Map
	grokCwdCount atomic.Int64 // entries in grokCwds, see grokCwdMaxSessions
	// grokCwdLookups holds the lookups of those still reading the disk (session id ->
	// *grokCwdLookup).
	grokCwdLookups sync.Map

	// maxRequestBytes bounds the JSON body of one backend request; larger batches are split.
	maxRequestBytes int
	// cumulativeWarning makes sure the cumulative-temporality warning is logged once.
	cumulativeWarning sync.Once
}

// NewAICodeOtelProcessor creates a new AICodeOtel processor
func NewAICodeOtelProcessor(config model.ShellTimeConfig) *AICodeOtelProcessor {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "unknown"
	}

	debug := config.AICodeOtel != nil && config.AICodeOtel.Debug != nil && *config.AICodeOtel.Debug
	var repos *model.GitRepositoryResolver
	if config.SendsRepository() {
		repos = model.NewGitRepositoryResolver(repositoryCacheTTL)
	}

	return &AICodeOtelProcessor{
		config: config,
		endpoint: model.Endpoint{
			Token:       config.Token,
			APIEndpoint: config.APIEndpoint,
		},
		hostname:        hostname,
		debug:           debug,
		cloudSessionID:  model.CloudSessionIDFromEnv(os.Getenv),
		repos:           repos,
		dropRepository:  !config.SendsRepository(),
		maxRequestBytes: model.AICodeOtelMaxRequestBytes,
	}
}

// repositoryCacheTTL is how long the daemon trusts what git said about a directory. A remote
// rarely changes; a folder that becomes a clone is picked up within this time.
const repositoryCacheTTL = 10 * time.Minute

// resolveRepository returns the canonical URL of the repository the resource's working
// directory belongs to, or "". A resource that names its repository itself needs no lookup.
func (p *AICodeOtelProcessor) resolveRepository(ctx context.Context, res *otelResource) string {
	if p.repos == nil || res.attrs.Pwd == "" {
		return ""
	}
	if _, ok := res.attrs.Attributes[model.AICodeRepositoryAttribute]; ok {
		return ""
	}
	repo := p.repos.Resolve(ctx, res.attrs.Pwd)
	res.repositoryRoot = repo.Root
	return repo.URL
}

// insideDir reports whether path is root or a directory below it.
func insideDir(path, root string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(root, filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// fillRepository adds the repository of the resource's working directory to a record that
// doesn't name one. It is seeded before the record's own attributes, so a
// vcs.repository.url.full that Claude Code sent on the record still wins, and it adds nothing
// when the agent named the repository on the resource (events carry that one already; metrics
// don't copy the resource's other attributes, and must not get a different one from the folder).
func fillRepository(attrs map[string]any, res *otelResource) map[string]any {
	if res.repository == "" {
		return attrs
	}
	if _, ok := attrs[model.AICodeRepositoryAttribute]; ok {
		return attrs
	}
	if _, ok := res.attrs.Attributes[model.AICodeRepositoryAttribute]; ok {
		return attrs
	}
	return setAttribute(attrs, model.AICodeRepositoryAttribute, res.repository)
}

// unfillRepository takes back the repository fillRepository added when the record named a
// working directory of its own outside the resource's work tree: the repository is the
// resource's folder's, not necessarily that one's. A subfolder of the same work tree keeps it,
// and so does a repository the record itself named.
func unfillRepository(attrs map[string]any, res *otelResource, filled bool, pwd string) {
	if !filled || pwd == "" || pwd == res.attrs.Pwd || insideDir(pwd, res.repositoryRoot) {
		return
	}
	delete(attrs, model.AICodeRepositoryAttribute)
}

// namesRepository reports whether a record's own attributes name its repository.
func namesRepository(attrs []*commonv1.KeyValue) bool {
	for _, attr := range attrs {
		if attr.GetKey() == model.AICodeRepositoryAttribute {
			return true
		}
	}
	return false
}

// fillCloudSessionID adds the daemon's cloud session id to the attributes of a Claude Code
// record that doesn't carry ccr.session.id yet. In a cloud VM the daemon is started by the
// session's SessionStart hook, so every Claude Code record it receives belongs to that session.
func (p *AICodeOtelProcessor) fillCloudSessionID(attrs map[string]any, source string) map[string]any {
	if p.cloudSessionID == "" || source != model.AICodeOtelSourceClaudeCode {
		return attrs
	}
	if _, ok := attrs[model.AICodeCloudSessionIDAttribute]; ok {
		return attrs
	}
	return setAttribute(attrs, model.AICodeCloudSessionIDAttribute, p.cloudSessionID)
}

// writeDebugFile appends JSON-formatted data to a debug file
func (p *AICodeOtelProcessor) writeDebugFile(filename string, data any) {
	debugDir := filepath.Join(os.TempDir(), "shelltime")
	if err := os.MkdirAll(debugDir, 0755); err != nil {
		slog.Error("AICodeOtel: Failed to create debug directory", "error", err)
		return
	}

	filePath := filepath.Join(debugDir, filename)
	f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		slog.Error("AICodeOtel: Failed to open debug file", "error", err, "path", filePath)
		return
	}
	defer f.Close()

	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		slog.Error("AICodeOtel: Failed to marshal debug data", "error", err)
		return
	}

	timestamp := time.Now().Format(time.RFC3339)
	if _, err := f.WriteString(fmt.Sprintf("\n--- %s ---\n%s\n", timestamp, jsonData)); err != nil {
		slog.Error("AICodeOtel: Failed to write debug data", "error", err)
	}
	slog.Debug("AICodeOtel: Wrote debug data", "path", filePath)
}

// otelResource is one OTLP resource together with what every record under it shares.
type otelResource struct {
	source string
	attrs  *model.AICodeOtelResourceAttributes
	// digest identifies the resource in stable ids. It is computed once per resource.
	digest [sha256.Size]byte
	// repository is the canonical URL of the git repository of the resource's working
	// directory, or "" (see resolveRepository).
	repository string
	// repositoryRoot is the top level of that repository's work tree.
	repositoryRoot string
}

// deterministicMarshal encodes OTLP messages byte-for-byte reproducibly, so an exporter retry of
// the same record hashes to the same id.
var deterministicMarshal = proto.MarshalOptions{Deterministic: true}

func newOtelResource(resource *resourcev1.Resource, source string) *otelResource {
	res := &otelResource{source: source, attrs: extractResourceAttributes(resource)}
	if resource != nil {
		if buf, err := deterministicMarshal.Marshal(resource); err == nil {
			res.digest = sha256.Sum256(buf)
		}
	}
	return res
}

// stableOtelID derives an event or metric id from its OTLP payload: the source, the resource,
// the instrumentation scope and the encoded record (or metric name and data point). Each part
// is length-prefixed so different splits never collide.
func stableOtelID(source string, resourceDigest [sha256.Size]byte, scope string, parts ...[]byte) string {
	h := sha256.New()
	write := func(b []byte) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(b)))
		h.Write(n[:])
		h.Write(b)
	}
	write([]byte(source))
	write(resourceDigest[:])
	write([]byte(scope))
	for _, part := range parts {
		write(part)
	}
	sum := h.Sum(nil)
	return model.AICodeOtelIDPrefix + hex.EncodeToString(sum[:20])
}

// stableMessageID is stableOtelID over a proto message. If the message can't be encoded, which
// doesn't happen for valid OTLP, it falls back to a random id.
func stableMessageID(res *otelResource, scope string, prefix string, msg proto.Message) string {
	buf, err := deterministicMarshal.Marshal(msg)
	if err != nil {
		slog.Debug("AICodeOtel: Failed to encode record for its id", "error", err)
		return uuid.New().String()
	}
	return stableOtelID(res.source, res.digest, scope, []byte(prefix), buf)
}

// ProcessMetrics receives OTEL metrics and forwards to backend immediately
func (p *AICodeOtelProcessor) ProcessMetrics(ctx context.Context, req *collmetricsv1.ExportMetricsServiceRequest) (*collmetricsv1.ExportMetricsServiceResponse, error) {
	slog.Debug("AICodeOtel: Processing metrics request", "resourceMetricsCount", len(req.GetResourceMetrics()), slog.Bool("debug", p.debug))

	if p.debug {
		p.writeDebugFile("aicode-otel-debug-metrics.txt", req)
	}

	for _, rm := range req.GetResourceMetrics() {
		resource := rm.GetResource()

		// Check if this is from Claude Code or Codex
		source := detectOtelSource(resource)
		if source == "" {
			slog.Debug("AICodeOtel: Skipping unknown resource")
			continue
		}

		// Extract resource attributes once for all metrics in this resource
		res := newOtelResource(resource, source)
		res.repository = p.resolveRepository(ctx, res)
		project := p.detectProject(resource, source)

		var metrics []model.AICodeOtelMetric
		for _, sm := range rm.GetScopeMetrics() {
			scope := sm.GetScope().GetName()
			for _, m := range sm.GetMetrics() {
				metrics = append(metrics, p.parseMetric(m, res, scope)...)
			}
		}

		if len(metrics) == 0 {
			continue
		}

		// Build and send request immediately - flat structure without session
		p.send(ctx, &model.AICodeOtelRequest{
			Host:    p.hostname,
			Project: project,
			Source:  source,
			Metrics: metrics,
		})
	}

	return &collmetricsv1.ExportMetricsServiceResponse{}, nil
}

// ProcessLogs receives OTEL logs/events and forwards to backend immediately
func (p *AICodeOtelProcessor) ProcessLogs(ctx context.Context, req *collogsv1.ExportLogsServiceRequest) (*collogsv1.ExportLogsServiceResponse, error) {
	slog.Debug("AICodeOtel: Processing logs request", "resourceLogsCount", len(req.GetResourceLogs()), slog.Bool("debug", p.debug))

	if p.debug {
		p.writeDebugFile("aicode-otel-debug-logs.txt", req)
	}

	for _, rl := range req.GetResourceLogs() {
		resource := rl.GetResource()

		// Check if this is from Claude Code or Codex
		source := detectOtelSource(resource)
		if source == "" {
			slog.Debug("AICodeOtel: Skipping unknown resource")
			continue
		}

		// Extract resource attributes once for all events in this resource
		res := newOtelResource(resource, source)
		res.repository = p.resolveRepository(ctx, res)
		project := p.detectProject(resource, source)

		var events []model.AICodeOtelEvent
		for _, sl := range rl.GetScopeLogs() {
			scope := sl.GetScope().GetName()
			for _, lr := range sl.GetLogRecords() {
				if event := p.parseLogRecord(lr, res, scope); event != nil {
					p.normalizeGrokEvent(ctx, event, res)
					events = append(events, *event)
				}
			}
		}

		if len(events) == 0 {
			continue
		}

		// Build and send request immediately - flat structure without session
		p.send(ctx, &model.AICodeOtelRequest{
			Host:    p.hostname,
			Project: project,
			Source:  source,
			Events:  events,
		})
	}

	return &collogsv1.ExportLogsServiceResponse{}, nil
}

// ProcessTraces receives OTEL spans and forwards them to the backend immediately
func (p *AICodeOtelProcessor) ProcessTraces(ctx context.Context, req *colltracev1.ExportTraceServiceRequest) (*colltracev1.ExportTraceServiceResponse, error) {
	slog.Debug("AICodeOtel: Processing traces request", "resourceSpansCount", len(req.GetResourceSpans()), slog.Bool("debug", p.debug))

	if p.debug {
		p.writeDebugFile("aicode-otel-debug-traces.txt", req)
	}

	for _, rs := range req.GetResourceSpans() {
		resource := rs.GetResource()

		source := detectOtelSource(resource)
		if source == "" {
			slog.Debug("AICodeOtel: Skipping unknown resource")
			continue
		}

		attrs := extractResourceAttributes(resource)
		var spans []model.AICodeOtelSpan
		for _, ss := range rs.GetScopeSpans() {
			for _, s := range ss.GetSpans() {
				if span := parseSpan(s, source, attrs); span != nil {
					if p.dropRepository {
						dropSpanRepository(span)
					}
					spans = append(spans, *span)
				}
			}
		}
		if len(spans) == 0 {
			continue
		}
		fillSpanSessionIDs(spans)

		p.send(ctx, &model.AICodeOtelRequest{
			Host:    p.hostname,
			Project: p.detectProject(resource, source),
			Source:  source,
			Spans:   spans,
		})
	}

	return &colltracev1.ExportTraceServiceResponse{}, nil
}

// spanIdentityAttributes are the account attributes Claude Code repeats on every span. They are
// the same for the whole session, so they are not forwarded with each span.
var spanIdentityAttributes = map[string]bool{
	"user.id":           true,
	"user.email":        true,
	"user.account_uuid": true,
	"user.account_id":   true,
	"organization.id":   true,
}

// parseSpan converts an OTLP span into an AICodeOtelSpan. It returns nil for a span without
// valid trace and span ids.
func parseSpan(s *tracev1.Span, source string, res *model.AICodeOtelResourceAttributes) *model.AICodeOtelSpan {
	traceID, spanID := otelID(s.GetTraceId(), 16), otelID(s.GetSpanId(), 8)
	if traceID == "" || spanID == "" {
		return nil
	}
	span := &model.AICodeOtelSpan{
		TraceID:           traceID,
		SpanID:            spanID,
		ParentSpanID:      otelID(s.GetParentSpanId(), 8),
		Name:              model.CapAICodeText(s.GetName(), model.AICodeOtelMaxAttributeBytes),
		Kind:              spanKind(s.GetKind()),
		StartTimeUnixNano: unixNano(s.GetStartTimeUnixNano()),
		EndTimeUnixNano:   unixNano(s.GetEndTimeUnixNano()),
		StatusMessage:     model.CapAICodeText(s.GetStatus().GetMessage(), model.AICodeOtelMaxAttributeBytes),
		SessionID:         firstNonEmpty(res.SessionID, res.ConversationID),
		ClientType:        source,
	}
	switch s.GetStatus().GetCode() {
	case tracev1.Status_STATUS_CODE_OK:
		span.StatusCode = "ok"
	case tracev1.Status_STATUS_CODE_ERROR:
		span.StatusCode = "error"
	}
	if span.EndTimeUnixNano < span.StartTimeUnixNano {
		span.EndTimeUnixNano = span.StartTimeUnixNano
	}

	var conversationID string
	for _, attr := range s.GetAttributes() {
		key := attr.GetKey()
		switch {
		// The session is kept in SessionID, not in the attributes.
		case key == "session.id":
			if id := anyString(attr.GetValue()); id != "" {
				span.SessionID = id
			}
		case key == "conversation.id":
			conversationID = anyString(attr.GetValue())
		case spanIdentityAttributes[key]:
			// Dropped: the same for every span of the session.
		default:
			span.Attributes = setAttribute(span.Attributes, key, anyValueToGo(attr.GetValue()))
		}
	}
	if span.SessionID == "" {
		span.SessionID = conversationID
	}

	for i, ev := range s.GetEvents() {
		if i >= model.AICodeOtelMaxSpanEvents {
			break
		}
		event := model.AICodeOtelSpanEvent{
			Name:         model.CapAICodeText(ev.GetName(), model.AICodeOtelMaxAttributeBytes),
			TimeUnixNano: unixNano(ev.GetTimeUnixNano()),
		}
		for _, attr := range ev.GetAttributes() {
			event.Attributes = setAttribute(event.Attributes, attr.GetKey(), anyValueToGo(attr.GetValue()))
		}
		span.Events = append(span.Events, event)
	}

	return span
}

// dropSpanRepository removes the repository from a span and its events
// (aiCodeOtel.sendRepository: false).
func dropSpanRepository(span *model.AICodeOtelSpan) {
	delete(span.Attributes, model.AICodeRepositoryAttribute)
	for i := range span.Events {
		delete(span.Events[i].Attributes, model.AICodeRepositoryAttribute)
	}
}

// fillSpanSessionIDs gives spans without a session id the one another span of the same trace
// carries.
func fillSpanSessionIDs(spans []model.AICodeOtelSpan) {
	sessions := make(map[string]string)
	for _, s := range spans {
		if s.SessionID != "" {
			if _, ok := sessions[s.TraceID]; !ok {
				sessions[s.TraceID] = s.SessionID
			}
		}
	}
	for i := range spans {
		if spans[i].SessionID == "" {
			spans[i].SessionID = sessions[spans[i].TraceID]
		}
	}
}

// otelID hex-encodes a trace or span id of the given byte length. A missing, malformed or
// all-zero id yields "".
func otelID(id []byte, size int) string {
	if len(id) != size {
		return ""
	}
	for _, b := range id {
		if b != 0 {
			return hex.EncodeToString(id)
		}
	}
	return ""
}

func spanKind(kind tracev1.Span_SpanKind) string {
	switch kind {
	case tracev1.Span_SPAN_KIND_INTERNAL:
		return "internal"
	case tracev1.Span_SPAN_KIND_SERVER:
		return "server"
	case tracev1.Span_SPAN_KIND_CLIENT:
		return "client"
	case tracev1.Span_SPAN_KIND_PRODUCER:
		return "producer"
	case tracev1.Span_SPAN_KIND_CONSUMER:
		return "consumer"
	}
	return ""
}

// unixNano converts an OTLP timestamp to int64, clamping values past the year 2262.
func unixNano(ts uint64) int64 {
	if ts > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(ts)
}

// send forwards a request to the backend, split so that each body stays within maxRequestBytes.
// Passthrough mode: failures are logged, not retried.
func (p *AICodeOtelProcessor) send(ctx context.Context, req *model.AICodeOtelRequest) {
	// A `shelltime vault set --value=…` the agent ran never leaves the machine as written
	model.RedactAICodeOtelVaultValues(req)
	maxBytes := p.maxRequestBytes
	if maxBytes <= 0 {
		maxBytes = model.AICodeOtelMaxRequestBytes
	}
	for _, chunk := range model.SplitAICodeOtelRequest(req, maxBytes) {
		resp, err := model.SendAICodeOtelData(ctx, chunk, p.endpoint)
		if err != nil {
			slog.Error("AICodeOtel: Failed to send data to backend", "error", err, "events", len(chunk.Events), "metrics", len(chunk.Metrics), "spans", len(chunk.Spans))
			continue
		}
		slog.Debug("AICodeOtel: Data sent to backend", "eventsProcessed", resp.EventsProcessed, "metricsProcessed", resp.MetricsProcessed, "spansProcessed", resp.SpansProcessed)
	}
}

// detectOtelSource checks the resource and returns the source type (claude-code, codex, cursor/Grok Build, or empty if unknown)
func detectOtelSource(resource *resourcev1.Resource) string {
	if resource == nil {
		return ""
	}

	for _, attr := range resource.GetAttributes() {
		if attr.GetKey() == "service.name" {
			serviceName := strings.ToLower(attr.GetValue().GetStringValue())
			if strings.Contains(serviceName, "claude") {
				return model.AICodeOtelSourceClaudeCode
			}
			if strings.Contains(serviceName, "codex") {
				return model.AICodeOtelSourceCodex
			}
			if isGrokService(serviceName) || strings.Contains(serviceName, "cursor") {
				return model.AICodeOtelSourceGrokBuild
			}
		}
	}
	return ""
}

// extractResourceAttributes extracts resource-level attributes from OTEL resource.
// Attributes without a dedicated field are kept in Attributes for the events.
func extractResourceAttributes(resource *resourcev1.Resource) *model.AICodeOtelResourceAttributes {
	attrs := &model.AICodeOtelResourceAttributes{}

	if resource == nil {
		return attrs
	}

	var accountID string
	var clientVersion string
	for _, attr := range resource.GetAttributes() {
		key := attr.GetKey()
		value := attr.GetValue()

		switch key {
		// Standard resource attributes
		case "session.id":
			attrs.SessionID = anyString(value)
		case "event.kind":
			attrs.EventKind = anyString(value)
		case "conversation.id", "cursor.conversation.id":
			attrs.ConversationID = anyString(value)
		case "app.version":
			attrs.AppVersion = anyString(value)
		case "client.version":
			clientVersion = anyString(value)
			attrs.Attributes = setAttribute(attrs.Attributes, key, anyValueToGo(value))
		case "app.entrypoint":
			attrs.Entrypoint = anyString(value)
		case "organization.id":
			attrs.OrganizationID = anyString(value)
		case "user.account_uuid":
			attrs.UserAccountUUID = anyString(value)
		case "user.account_id":
			accountID = anyString(value)
		case "terminal.type":
			attrs.TerminalType = anyString(value)
		case "os.type":
			attrs.OSType = anyString(value)
		case "os.version":
			attrs.OSVersion = anyString(value)
		case "host.arch":
			attrs.HostArch = anyString(value)
		// Additional identifiers
		case "user.id":
			attrs.UserID = anyString(value)
		case "user.email":
			attrs.UserEmail = anyString(value)
		// Custom resource attributes (from OTEL_RESOURCE_ATTRIBUTES)
		case "user.name":
			attrs.UserName = anyString(value)
		case "machine.name":
			attrs.MachineName = anyString(value)
		case "team.id":
			attrs.TeamID = anyString(value)
		case "pwd":
			attrs.Pwd = anyString(value)
		case "project", "project.path":
			// The request-level project, see detectProject.

		// Kept as fields and also forwarded in the attributes.
		case "service.name":
			attrs.ServiceName = anyString(value)
			attrs.Attributes = setAttribute(attrs.Attributes, key, anyValueToGo(value))
		case "service.version":
			attrs.ServiceVersion = anyString(value)
			attrs.Attributes = setAttribute(attrs.Attributes, key, anyValueToGo(value))
		case "wsl.version":
			attrs.WSLVersion = anyString(value)
			attrs.Attributes = setAttribute(attrs.Attributes, key, anyValueToGo(value))
		case "host.name":
			attrs.HostName = anyString(value)
			attrs.Attributes = setAttribute(attrs.Attributes, key, anyValueToGo(value))
		default:
			// env, vcs.*, custom OTEL_RESOURCE_ATTRIBUTES keys, ...
			attrs.Attributes = setAttribute(attrs.Attributes, key, anyValueToGo(value))
		}
	}
	// Claude sends both user.account_uuid and the tagged user.account_id; Codex only the latter.
	if attrs.UserAccountUUID == "" {
		attrs.UserAccountUUID = accountID
	}
	if attrs.AppVersion == "" {
		attrs.AppVersion = clientVersion
	}

	return attrs
}

// applyResourceAttributesToMetric copies resource attributes into a metric
func applyResourceAttributesToMetric(metric *model.AICodeOtelMetric, attrs *model.AICodeOtelResourceAttributes) {
	// Standard resource attributes
	metric.SessionID = attrs.SessionID
	metric.ConversationID = attrs.ConversationID
	metric.UserAccountUUID = attrs.UserAccountUUID
	metric.OrganizationID = attrs.OrganizationID
	metric.TerminalType = attrs.TerminalType
	metric.AppVersion = attrs.AppVersion
	metric.OSType = attrs.OSType
	metric.OSVersion = attrs.OSVersion
	metric.HostArch = attrs.HostArch

	// Additional identifiers
	metric.UserID = attrs.UserID
	metric.UserEmail = attrs.UserEmail

	// Custom resource attributes
	metric.UserName = attrs.UserName
	metric.MachineName = firstNonEmpty(attrs.MachineName, attrs.HostName)
	metric.TeamID = attrs.TeamID
	metric.Pwd = attrs.Pwd
}

// applyResourceAttributesToEvent copies resource attributes into an event
func applyResourceAttributesToEvent(event *model.AICodeOtelEvent, attrs *model.AICodeOtelResourceAttributes) {
	// Standard resource attributes
	event.SessionID = attrs.SessionID
	event.EventKind = attrs.EventKind
	event.ConversationID = attrs.ConversationID
	event.UserAccountUUID = attrs.UserAccountUUID
	event.OrganizationID = attrs.OrganizationID
	event.TerminalType = attrs.TerminalType
	event.AppVersion = attrs.AppVersion
	event.OSType = attrs.OSType
	event.OSVersion = attrs.OSVersion
	event.HostArch = attrs.HostArch

	// Additional identifiers
	event.UserID = attrs.UserID
	event.UserEmail = attrs.UserEmail

	// Custom resource attributes
	event.UserName = attrs.UserName
	event.MachineName = firstNonEmpty(attrs.MachineName, attrs.HostName)
	event.TeamID = attrs.TeamID
	event.Pwd = attrs.Pwd
}

// detectProject extracts project from resource attributes or environment
func (p *AICodeOtelProcessor) detectProject(resource *resourcev1.Resource, source string) string {
	// First check resource attributes
	if resource != nil {
		for _, attr := range resource.GetAttributes() {
			if attr.GetKey() == "project" || attr.GetKey() == "project.path" {
				return attr.GetValue().GetStringValue()
			}
		}
	}

	// Fall back to environment variables based on source
	if source == model.AICodeOtelSourceClaudeCode {
		if project := os.Getenv("CLAUDE_CODE_PROJECT"); project != "" {
			return project
		}
	} else if source == model.AICodeOtelSourceCodex {
		if project := os.Getenv("CODEX_PROJECT"); project != "" {
			return project
		}
	} else if source == model.AICodeOtelSourceGrokBuild {
		if project := firstNonEmpty(os.Getenv("GROK_PROJECT"), os.Getenv("GROK_WORKSPACE_ROOT")); project != "" {
			return project
		}
		// Grok Build's audited resource has no cwd, and OTEL_RESOURCE_ATTRIBUTES is ignored.
		// The daemon's PWD is not the session folder.
		return "unknown"
	}

	if pwd := os.Getenv("PWD"); pwd != "" {
		return pwd
	}

	return "unknown"
}

// parseMetric parses an OTEL metric into AICodeOtelMetric(s)
func (p *AICodeOtelProcessor) parseMetric(m *metricsv1.Metric, res *otelResource, scope string) []model.AICodeOtelMetric {
	name := m.GetName()
	metricType := mapMetricName(name)
	if metricType == "" {
		return nil // Unknown metric, skip
	}

	var dataPoints []*metricsv1.NumberDataPoint
	switch data := m.GetData().(type) {
	case *metricsv1.Metric_Sum:
		if data.Sum.GetAggregationTemporality() == metricsv1.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE {
			p.warnCumulative(name)
		}
		dataPoints = data.Sum.GetDataPoints()
	case *metricsv1.Metric_Gauge:
		dataPoints = data.Gauge.GetDataPoints()
	}

	metrics := make([]model.AICodeOtelMetric, 0, len(dataPoints))
	for _, dp := range dataPoints {
		value := getDataPointValue(dp)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue // not representable in JSON
		}
		ts := dp.GetTimeUnixNano()
		metric := model.AICodeOtelMetric{
			MetricID:    stableMessageID(res, scope, name, dp),
			MetricType:  metricType,
			Timestamp:   int64(ts / 1e9),
			TimestampMs: int64(ts / 1e6),
			Value:       value,
			ClientType:  res.source,
		}
		// Apply resource attributes first
		applyResourceAttributesToMetric(&metric, res.attrs)
		// Seeded before the data point's attributes, so they can't crowd it out; a ccr.session.id
		// on the data point still wins.
		metric.Attributes = p.fillCloudSessionID(metric.Attributes, res.source)
		_, had := metric.Attributes[model.AICodeRepositoryAttribute]
		metric.Attributes = fillRepository(metric.Attributes, res)
		_, has := metric.Attributes[model.AICodeRepositoryAttribute]
		// Then extract data point attributes (can override resource attrs)
		for _, attr := range dp.GetAttributes() {
			applyMetricAttribute(&metric, attr, metricType)
		}
		unfillRepository(metric.Attributes, res, has && !had && !namesRepository(dp.GetAttributes()), metric.Pwd)
		if p.dropRepository {
			delete(metric.Attributes, model.AICodeRepositoryAttribute)
		}
		metrics = append(metrics, metric)
	}

	return metrics
}

// warnCumulative logs once that a metric arrived with cumulative temporality. The server sums
// data points, so cumulative values are counted again on every export.
func (p *AICodeOtelProcessor) warnCumulative(metricName string) {
	p.cumulativeWarning.Do(func() {
		slog.Warn("AICodeOtel: Received cumulative metrics; ShellTime expects delta temporality, so totals will be inflated. Set OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE=delta (shelltime cc install does this).", "metric", metricName)
	})
}

// eventFallbacks collects attributes that only apply when a preferred one is absent, since OTLP
// attributes arrive in no particular order.
type eventFallbacks struct {
	effort               string
	modelReasoningEffort string
	reasoningEffort      string
	costMicros           *float64
	durationSecs         *float64
	err                  string
	errMessage           string
	errType              string
	errCategory          string
	promptText           string
	callID               string
	toolUseID            string
	appEntrypoint        string
	originator           string
	toolInput            string
	argumentsInput       string
	fullCommand          string
}

func (f *eventFallbacks) apply(event *model.AICodeOtelEvent, res *model.AICodeOtelResourceAttributes) {
	if effort := firstNonEmpty(f.effort, f.modelReasoningEffort, f.reasoningEffort); effort != "" {
		event.ReasoningEffort = effort
	}
	if event.CostUSD == nil && f.costMicros != nil {
		event.CostUSD = new(*f.costMicros / 1e6)
	}
	if event.DurationMs == nil && f.durationSecs != nil {
		event.DurationMs = new(int(math.Round(*f.durationSecs * 1000)))
	}
	event.Error = firstNonEmpty(f.err, f.errMessage, f.errType, f.errCategory)
	if event.Prompt == "" {
		event.Prompt = f.promptText
	}
	event.CallID = firstNonEmpty(f.callID, f.toolUseID)
	if input := firstNonEmpty(f.toolInput, f.argumentsInput, f.fullCommand); input != "" {
		event.ToolInput = input
	}
	// The server reads the command here to find the pull requests a session opened
	if command, _ := event.ToolParameters["full_command"].(string); command == "" && f.fullCommand != "" {
		event.ToolParameters = setAttribute(event.ToolParameters, "full_command", f.fullCommand)
	}
	event.Entrypoint = firstNonEmpty(f.appEntrypoint, res.Entrypoint, f.originator, res.ServiceName)
}

// parseLogRecord parses an OTEL log record into a AICodeOtelEvent. It returns nil for records
// that aren't events and for dropped events.
func (p *AICodeOtelProcessor) parseLogRecord(lr *logsv1.LogRecord, res *otelResource, scope string) *model.AICodeOtelEvent {
	eventType := normalizeOtelEventName(resolveEventName(lr))
	if eventType == "" {
		return nil
	}

	ts := lr.GetTimeUnixNano()
	if ts == 0 {
		ts = lr.GetObservedTimeUnixNano()
	}
	event := &model.AICodeOtelEvent{
		EventID:     stableMessageID(res, scope, "", lr),
		EventType:   eventType,
		Timestamp:   int64(ts / 1e9),
		TimestampMs: int64(ts / 1e6),
		ClientType:  res.source,
	}

	// Apply resource attributes first
	applyResourceAttributesToEvent(event, res.attrs)

	// Resource attributes without a field (service.*, env, vcs.*, ...) are seeded first, so a
	// record with many attributes can't crowd them out; the record's own values override them.
	keys := make([]string, 0, len(res.attrs.Attributes))
	for key := range res.attrs.Attributes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		event.Attributes = setAttribute(event.Attributes, key, res.attrs.Attributes[key])
	}
	// Seeded the same way: a ccr.session.id on the record itself still wins.
	event.Attributes = p.fillCloudSessionID(event.Attributes, res.source)
	_, had := event.Attributes[model.AICodeRepositoryAttribute]
	event.Attributes = fillRepository(event.Attributes, res)
	_, has := event.Attributes[model.AICodeRepositoryAttribute]

	var fallbacks eventFallbacks
	for _, attr := range lr.GetAttributes() {
		applyEventAttribute(event, &fallbacks, attr.GetKey(), attr.GetValue())
	}
	fallbacks.apply(event, res.attrs)
	if isUnusedCodexSSEEvent(event) {
		return nil
	}
	unfillRepository(event.Attributes, res, has && !had && !namesRepository(lr.GetAttributes()), event.Pwd)

	if event.SessionID == "" && event.ConversationID != "" {
		event.SessionID = event.ConversationID
	}
	if p.dropRepository {
		delete(event.Attributes, model.AICodeRepositoryAttribute)
	}

	return event
}

// isUnusedCodexSSEEvent reports whether a Codex sse_event carries neither usage nor an error, which
// the server never stores (handler/ccotel.go isDroppableCCEvent): one per streamed chunk (*.delta,
// dropped even with an error) and per lifecycle step. Usage comes only from response.completed.
// `shelltime codex install` turns the chunks off at the source (otel.log_sse_deltas = false); this
// covers configs from before it, and the lifecycle steps.
func isUnusedCodexSSEEvent(event *model.AICodeOtelEvent) bool {
	if event.EventType != model.AICodeEventSSEEvent {
		return false
	}
	if strings.HasSuffix(event.EventKind, ".delta") {
		return true
	}
	return event.EventKind != model.AICodeSSEEventKindCompleted && event.Error == ""
}

// applyEventAttribute maps one log record attribute onto the event. Attributes without a field
// go to the attributes catch-all.
func applyEventAttribute(event *model.AICodeOtelEvent, f *eventFallbacks, key string, value *commonv1.AnyValue) {
	switch key {
	case "event.name":
		// Resolved before the attributes, see resolveEventName.
	case "event.kind", "event_kind", "eventKind":
		event.EventKind = anyString(value)
	case "event.timestamp":
		event.EventTimestamp = anyString(value)
	case "event.sequence":
		event.Sequence = optInt64Ref(value)
	case "prompt.id":
		event.PromptID = anyString(value)
	case "request_id":
		event.RequestID = anyString(value)
	case "speed":
		event.Speed = anyString(value)
	case "query_source":
		event.QuerySource = anyString(value)
	case "effort":
		f.effort = anyString(value)
	case "model_reasoning_effort":
		f.modelReasoningEffort = anyString(value)
	case "reasoning_effort", "reasoningEffort":
		f.reasoningEffort = anyString(value)
	case "model":
		event.Model = anyString(value)

	// Cost, duration and tokens
	case "cost_usd":
		event.CostUSD = optFloat(value)
	case "cost_usd_micros":
		f.costMicros = optFloat(value)
	case "duration_ms":
		event.DurationMs = optInt(value)
	case "duration_secs":
		f.durationSecs = optFloat(value)
	case "input_tokens", "input_token_count", "cursor.api.request.input_tokens":
		event.InputTokens = optInt(value)
	case "output_tokens", "output_token_count", "cursor.api.request.output_tokens":
		event.OutputTokens = optInt(value)
	case "cache_read_tokens", "cache_token_count", "cached_token_count", "cachedTokenCount", "cursor.api.request.cache_read_tokens":
		event.CacheReadTokens = optInt(value)
	case "cache_creation_tokens", "cache_write_token_count", "cacheWriteTokenCount", "cursor.api.request.cache_creation_tokens":
		event.CacheCreationTokens = optInt(value)
	case "reasoning_tokens", "reasoning_token_count", "reasoningTokenCount", "cursor.api.request.reasoning_tokens":
		event.ReasoningTokens = optInt(value)
	case "tool_tokens", "toolTokens":
		event.ToolTokens = optInt(value)
	case "tool_token_count", "toolTokenCount":
		// Codex sends the response's total_tokens under this name; it is not a tool token count.
		if n, ok := optInt64(value); ok {
			event.Attributes = setAttribute(event.Attributes, "total_token_count", n)
		}

	// Tools
	case "tool_name":
		event.ToolName = anyString(value)
	case "success":
		event.Success = optBool(value)
	case "decision":
		event.Decision = anyString(value)
	case "source":
		event.Source = anyString(value)
	case "call_id", "callId":
		f.callID = anyString(value)
	case "tool_use_id":
		f.toolUseID = anyString(value)
	case "tool_parameters":
		// Claude sends a JSON object encoded as a string.
		raw := anyString(value)
		var params map[string]any
		if err := json.Unmarshal([]byte(raw), &params); err == nil && params != nil {
			event.ToolParameters = params
		} else {
			event.Attributes = setAttribute(event.Attributes, key, raw)
		}
	case "tool_input":
		f.toolInput = model.CapAICodeText(anyJSONString(value), model.AICodeOtelMaxTextBytes)
	case "arguments":
		// Codex: raw tool arguments, JSON or freeform (apply_patch).
		f.argumentsInput = model.CapAICodeText(anyJSONString(value), model.AICodeOtelMaxTextBytes)
	case "full_command":
		cmd := model.CapAICodeText(anyString(value), model.AICodeOtelMaxTextBytes)
		f.fullCommand = cmd
		event.Attributes = setAttribute(event.Attributes, key, cmd)
	case "tool_arguments", "toolArguments":
		raw := anyJSONString(value)
		var args map[string]any
		if err := json.Unmarshal([]byte(raw), &args); err == nil && args != nil {
			event.ToolArguments = args
		} else if raw != "" {
			f.argumentsInput = model.CapAICodeText(raw, model.AICodeOtelMaxTextBytes)
		}
	case "output", "tool_output", "toolOutput":
		event.ToolOutput = model.CapAICodeText(anyString(value), model.AICodeOtelMaxTextBytes)

	// Errors: error wins over error.message/error_message, which wins over error_type, then error_category.
	case "error":
		f.err = anyString(value)
	case "error.message", "error_message":
		f.errMessage = anyString(value)
	case "error_type":
		f.errType = anyString(value)
		event.Attributes = setAttribute(event.Attributes, key, f.errType)
	case "error_category":
		f.errCategory = anyString(value)
		event.Attributes = setAttribute(event.Attributes, key, f.errCategory)

	// Prompts and responses
	case "prompt_length":
		event.PromptLength = optInt(value)
	case "prompt":
		if s := anyString(value); !isRedacted(s) {
			event.Prompt = s
		}
	case "prompt_text":
		if s := anyString(value); !isRedacted(s) {
			f.promptText = s
		}
	case "prompt_encrypted", "promptEncrypted":
		if b := optBool(value); b != nil {
			event.PromptEncrypted = *b
		}
	case "response":
		if s := anyString(value); !isRedacted(s) {
			event.Response = model.CapAICodeText(s, model.AICodeOtelMaxTextBytes)
		}
	case "response_length":
		event.ResponseLength = optInt(value)
	case "rationale":
		// Codex guardian_assessment: the reviewer's reasoning, up to 64 KB from Codex. It stays in
		// the attributes, where clients read it, with more room than the catch-all gives.
		event.Attributes = setTextAttribute(event.Attributes, key, anyString(value), model.AICodeOtelMaxLongAttributeBytes)

	// API requests
	case "status_code", "http.response.status_code":
		event.StatusCode = optInt(value)
	case "attempt":
		event.Attempt = optInt(value)
	case "language":
		event.Language = anyString(value)
	case "provider", "provider_name", "providerName":
		event.Provider = anyString(value)

	// Codex conversation_starts
	case "auth_mode", "authMode":
		event.AuthMode = anyString(value)
	case "slug":
		event.Slug = anyString(value)
	case "context_window", "contextWindow":
		event.ContextWindow = optInt(value)
	case "approval_policy", "approvalPolicy":
		event.ApprovalPolicy = anyString(value)
	case "sandbox_policy", "sandboxPolicy":
		event.SandboxPolicy = anyString(value)
	case "mcp_servers", "mcpServers":
		event.MCPServers = stringList(value)
	case "profile", "active_profile", "activeProfile":
		event.Profile = anyString(value)
	case "reasoning_enabled", "reasoningEnabled":
		event.ReasoningEnabled = optBool(value)
	case "reasoning_summary", "reasoningSummary":
		event.ReasoningSummary = anyString(value)
	case "max_output_tokens", "maxOutputTokens":
		event.MaxOutputTokens = optInt(value)
	case "auto_compact_token_limit", "autoCompactTokenLimit":
		event.AutoCompactTokenLimit = optInt(value)

	// Entrypoint: app.entrypoint, then Codex originator, then service.name
	case "app.entrypoint":
		f.appEntrypoint = anyString(value)
	case "originator":
		f.originator = anyString(value)

	// Identity attributes on the record override the resource's.
	case "conversation.id", "conversationId", "cursor.conversation.id":
		event.ConversationID = anyString(value)
	case "user.id":
		event.UserID = anyString(value)
	case "user.email":
		event.UserEmail = anyString(value)
	case "session.id":
		event.SessionID = anyString(value)
	case "app.version":
		event.AppVersion = anyString(value)
	case "client.version":
		if event.AppVersion == "" {
			event.AppVersion = anyString(value)
		}
		event.Attributes = setAttribute(event.Attributes, key, anyValueToGo(value))
	case "organization.id":
		event.OrganizationID = anyString(value)
	case "user.account_uuid":
		event.UserAccountUUID = anyString(value)
	case "user.account_id":
		if event.UserAccountUUID == "" {
			event.UserAccountUUID = anyString(value)
		}
	case "terminal.type":
		event.TerminalType = anyString(value)
	case "os.type":
		event.OSType = anyString(value)
	case "os.version":
		event.OSVersion = anyString(value)
	case "host.arch":
		event.HostArch = anyString(value)
	case "user.name":
		event.UserName = anyString(value)
	case "machine.name":
		event.MachineName = anyString(value)
	case "team.id":
		event.TeamID = anyString(value)
	case "pwd":
		event.Pwd = anyString(value)
	case "project", "project.path":
		// The request-level project, see detectProject.

	default:
		event.Attributes = setAttribute(event.Attributes, key, anyValueToGo(value))
	}
}

// resolveEventName returns the event name of a log record: the event.name attribute, then the
// record's EventName field, then a string body that looks like an event name.
func resolveEventName(lr *logsv1.LogRecord) string {
	for _, attr := range lr.GetAttributes() {
		if attr.GetKey() == "event.name" {
			if name := strings.TrimSpace(anyString(attr.GetValue())); name != "" {
				return name
			}
		}
	}
	if name := strings.TrimSpace(lr.GetEventName()); name != "" {
		return name
	}
	if body := strings.TrimSpace(lr.GetBody().GetStringValue()); body != "" && len(body) <= 128 && !strings.ContainsAny(body, " \t\r\n") {
		return body
	}
	return ""
}

// normalizeOtelEventName strips agent prefixes (claude_code., codex., grok_code., cursor.) and
// normalizes dotted Enterprise Cursor event names, returning "" for dropped events.
func normalizeOtelEventName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimPrefix(name, "claude_code.")
	name = strings.TrimPrefix(name, "codex.")
	name = strings.TrimPrefix(name, "grok_code.")
	name = strings.TrimPrefix(name, "cursor.")
	switch name {
	case "api.request":
		name = model.AICodeEventApiRequest
	case "api.error":
		name = model.AICodeEventApiError
	case "tool.result":
		name = model.AICodeEventToolResult
	case "tool.decision":
		name = model.AICodeEventToolDecision
	}
	if model.IsDroppedAICodeOtelEvent(name) {
		return ""
	}
	return name
}

// mapMetricName maps OTEL metric names to our internal types. grok_code.tool.decision stays out:
// it counts every tool, not only edits, and the tool_decision events carry the same decisions.
func mapMetricName(name string) string {
	switch name {
	case "claude_code.session.count", "grok_code.session.count":
		return model.AICodeMetricSessionCount
	case "claude_code.token.usage", "grok_code.token.usage", "cursor.token.usage":
		return model.AICodeMetricTokenUsage
	case "claude_code.cost.usage", "cursor.cost.usage":
		return model.AICodeMetricCostUsage
	case "claude_code.lines_of_code.count":
		return model.AICodeMetricLinesOfCodeCount
	case "claude_code.commit.count":
		return model.AICodeMetricCommitCount
	case "claude_code.pull_request.count":
		return model.AICodeMetricPullRequestCount
	case "claude_code.active_time.total":
		return model.AICodeMetricActiveTimeTotal
	case "claude_code.code_edit_tool.decision":
		return model.AICodeMetricCodeEditToolDecision
	default:
		return ""
	}
}

// normalizeOtelTokenType converts snake_case token types emitted by Grok Build / Cursor OTEL
// into ShellTime's canonical camelCase token types expected by the server.
func normalizeOtelTokenType(raw string) string {
	switch strings.TrimSpace(raw) {
	case "cache_read":
		return model.AICodeTokenTypeCacheRead
	case "cache_creation":
		return model.AICodeTokenTypeCacheCreation
	default:
		return raw
	}
}

// getDataPointValue extracts the numeric value from a data point
func getDataPointValue(dp *metricsv1.NumberDataPoint) float64 {
	switch v := dp.GetValue().(type) {
	case *metricsv1.NumberDataPoint_AsDouble:
		return v.AsDouble
	case *metricsv1.NumberDataPoint_AsInt:
		return float64(v.AsInt)
	default:
		return 0
	}
}

// applyMetricAttribute applies an attribute to a metric
func applyMetricAttribute(metric *model.AICodeOtelMetric, attr *commonv1.KeyValue, metricType string) {
	key := attr.GetKey()
	value := attr.GetValue()

	switch key {
	case "type":
		// token_usage: input/output/cacheRead/cacheCreation/reasoning; lines_of_code: added/removed;
		// active_time: user/cli, which is no token type.
		switch metricType {
		case model.AICodeMetricTokenUsage:
			metric.TokenType = normalizeOtelTokenType(anyString(value))
		case model.AICodeMetricLinesOfCodeCount:
			metric.LinesType = anyString(value)
		default:
			metric.Attributes = setAttribute(metric.Attributes, key, anyValueToGo(value))
		}
	case "cursor.token.type":
		if metricType == model.AICodeMetricTokenUsage {
			metric.TokenType = normalizeOtelTokenType(anyString(value))
		} else {
			metric.Attributes = setAttribute(metric.Attributes, key, anyValueToGo(value))
		}
	case "model":
		metric.Model = anyString(value)
	case "tool", "tool_name":
		metric.Tool = anyString(value)
	case "decision":
		metric.Decision = anyString(value)
	case "language":
		metric.Language = anyString(value)
	// Resource attributes at data point level - apply them (override if already set from resource)
	case "session.id":
		metric.SessionID = anyString(value)
	case "conversation.id", "cursor.conversation.id":
		metric.ConversationID = anyString(value)
	case "user.account_uuid":
		metric.UserAccountUUID = anyString(value)
	case "user.account_id":
		if metric.UserAccountUUID == "" {
			metric.UserAccountUUID = anyString(value)
		}
	case "organization.id":
		metric.OrganizationID = anyString(value)
	case "terminal.type":
		metric.TerminalType = anyString(value)
	case "app.version":
		metric.AppVersion = anyString(value)
	case "client.version":
		if metric.AppVersion == "" {
			metric.AppVersion = anyString(value)
		}
		metric.Attributes = setAttribute(metric.Attributes, key, anyValueToGo(value))
	case "os.type":
		metric.OSType = anyString(value)
	case "os.version":
		metric.OSVersion = anyString(value)
	case "host.arch":
		metric.HostArch = anyString(value)
	// Additional identifiers at data point level
	case "user.id":
		metric.UserID = anyString(value)
	case "user.email":
		metric.UserEmail = anyString(value)
	// OTEL_RESOURCE_ATTRIBUTES keys, which Claude Code copies onto data points
	case "user.name":
		metric.UserName = anyString(value)
	case "machine.name":
		metric.MachineName = anyString(value)
	case "team.id":
		metric.TeamID = anyString(value)
	case "pwd":
		metric.Pwd = anyString(value)
	default:
		metric.Attributes = setAttribute(metric.Attributes, key, anyValueToGo(value))
	}
}

// --- OTLP value helpers --------------------------------------------------------
//
// Claude Code and Codex encode the same logical type differently (Codex formats many numbers
// and flags as strings), so each helper accepts every encoding seen in practice and reports
// whether a value was present, so that 0 and false are kept.

// optInt64 reads an integer from an int, a double (rounded) or a numeric string.
func optInt64(v *commonv1.AnyValue) (int64, bool) {
	switch x := v.GetValue().(type) {
	case *commonv1.AnyValue_IntValue:
		return x.IntValue, true
	case *commonv1.AnyValue_DoubleValue:
		return floatToInt64(x.DoubleValue)
	case *commonv1.AnyValue_StringValue:
		s := strings.TrimSpace(x.StringValue)
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return floatToInt64(f)
		}
	}
	return 0, false
}

func floatToInt64(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) >= math.MaxInt64 {
		return 0, false
	}
	return int64(math.Round(f)), true
}

func optInt(v *commonv1.AnyValue) *int {
	if n, ok := optInt64(v); ok {
		return new(int(n))
	}
	return nil
}

func optInt64Ref(v *commonv1.AnyValue) *int64 {
	if n, ok := optInt64(v); ok {
		return new(n)
	}
	return nil
}

// optFloat reads a number from a double, an int or a numeric string.
func optFloat(v *commonv1.AnyValue) *float64 {
	var f float64
	switch x := v.GetValue().(type) {
	case *commonv1.AnyValue_DoubleValue:
		f = x.DoubleValue
	case *commonv1.AnyValue_IntValue:
		f = float64(x.IntValue)
	case *commonv1.AnyValue_StringValue:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(x.StringValue), 64)
		if err != nil {
			return nil
		}
		f = parsed
	default:
		return nil
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return new(f)
}

// optBool reads a flag from a bool or the strings "true"/"false".
func optBool(v *commonv1.AnyValue) *bool {
	switch x := v.GetValue().(type) {
	case *commonv1.AnyValue_BoolValue:
		return new(x.BoolValue)
	case *commonv1.AnyValue_StringValue:
		switch strings.ToLower(strings.TrimSpace(x.StringValue)) {
		case "true":
			return new(true)
		case "false":
			return new(false)
		}
	}
	return nil
}

// stringList reads a list from an array or a comma-separated string (Codex joins mcp_servers
// with ", ").
func stringList(v *commonv1.AnyValue) []string {
	var items []string
	switch x := v.GetValue().(type) {
	case *commonv1.AnyValue_ArrayValue:
		for _, item := range x.ArrayValue.GetValues() {
			items = append(items, anyString(item))
		}
	case *commonv1.AnyValue_StringValue:
		items = strings.Split(x.StringValue, ",")
	}
	var out []string
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// anyString reads a scalar as a string. Non-string scalars are formatted; arrays and maps yield "".
func anyString(v *commonv1.AnyValue) string {
	switch x := v.GetValue().(type) {
	case *commonv1.AnyValue_StringValue:
		return x.StringValue
	case *commonv1.AnyValue_IntValue:
		return strconv.FormatInt(x.IntValue, 10)
	case *commonv1.AnyValue_DoubleValue:
		return strconv.FormatFloat(x.DoubleValue, 'f', -1, 64)
	case *commonv1.AnyValue_BoolValue:
		return strconv.FormatBool(x.BoolValue)
	}
	return ""
}

// anyJSONString reads a value meant to be text: strings as they are, arrays and maps as JSON.
func anyJSONString(v *commonv1.AnyValue) string {
	switch v.GetValue().(type) {
	case *commonv1.AnyValue_ArrayValue, *commonv1.AnyValue_KvlistValue:
		buf, err := json.Marshal(anyValueToGo(v))
		if err != nil {
			return ""
		}
		return string(buf)
	}
	return anyString(v)
}

// anyValueToGo converts any OTLP value to a JSON-encodable Go value, recursing into arrays and
// key/value lists. Non-finite doubles become strings, since JSON can't represent them.
func anyValueToGo(v *commonv1.AnyValue) any {
	switch x := v.GetValue().(type) {
	case *commonv1.AnyValue_StringValue:
		return x.StringValue
	case *commonv1.AnyValue_BoolValue:
		return x.BoolValue
	case *commonv1.AnyValue_IntValue:
		return x.IntValue
	case *commonv1.AnyValue_DoubleValue:
		if math.IsNaN(x.DoubleValue) || math.IsInf(x.DoubleValue, 0) {
			return strconv.FormatFloat(x.DoubleValue, 'f', -1, 64)
		}
		return x.DoubleValue
	case *commonv1.AnyValue_ArrayValue:
		values := x.ArrayValue.GetValues()
		out := make([]any, 0, len(values))
		for _, item := range values {
			out = append(out, anyValueToGo(item))
		}
		return out
	case *commonv1.AnyValue_KvlistValue:
		values := x.KvlistValue.GetValues()
		out := make(map[string]any, len(values))
		for _, kv := range values {
			out[kv.GetKey()] = anyValueToGo(kv.GetValue())
		}
		return out
	case *commonv1.AnyValue_BytesValue:
		return base64.StdEncoding.EncodeToString(x.BytesValue)
	}
	return nil
}

// setAttribute adds key to the attributes catch-all, enforcing its limits: string values are
// capped at AICodeOtelMaxAttributeBytes and at most AICodeOtelMaxAttributes keys are kept.
// Empty values are skipped. It returns the (possibly new) map.
func setAttribute(attrs map[string]any, key string, value any) map[string]any {
	return putAttribute(attrs, key, capAttributeValue(value, 0))
}

// setTextAttribute stores a long text attribute capped at maxBytes instead of
// AICodeOtelMaxAttributeBytes.
func setTextAttribute(attrs map[string]any, key, value string, maxBytes int) map[string]any {
	return putAttribute(attrs, key, model.CapAICodeText(value, maxBytes))
}

// putAttribute stores an already capped value, skipping empty ones and new keys past
// AICodeOtelMaxAttributes.
func putAttribute(attrs map[string]any, key string, value any) map[string]any {
	if value == nil || value == "" || key == "" {
		return attrs
	}
	if _, exists := attrs[key]; !exists && len(attrs) >= model.AICodeOtelMaxAttributes {
		return attrs
	}
	if attrs == nil {
		attrs = make(map[string]any)
	}
	attrs[key] = value
	return attrs
}

// maxAttributeDepth and maxAttributeItems bound nested arrays and maps in attribute values.
const (
	maxAttributeDepth = 4
	maxAttributeItems = model.AICodeOtelMaxAttributes
)

func capAttributeValue(value any, depth int) any {
	switch x := value.(type) {
	case string:
		return model.CapAICodeText(x, model.AICodeOtelMaxAttributeBytes)
	case []any:
		if depth >= maxAttributeDepth {
			return nil
		}
		if len(x) > maxAttributeItems {
			x = x[:maxAttributeItems]
		}
		out := make([]any, 0, len(x))
		for _, item := range x {
			out = append(out, capAttributeValue(item, depth+1))
		}
		return out
	case map[string]any:
		if depth >= maxAttributeDepth {
			return nil
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > maxAttributeItems {
			keys = keys[:maxAttributeItems]
		}
		out := make(map[string]any, len(keys))
		for _, k := range keys {
			out[k] = capAttributeValue(x[k], depth+1)
		}
		return out
	}
	return value
}

// isRedacted reports whether a content attribute holds a redaction placeholder instead of text
// (Claude Code sends <REDACTED>, Codex [REDACTED]).
func isRedacted(s string) bool {
	switch strings.TrimSpace(s) {
	case "<REDACTED>", "[REDACTED]":
		return true
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
