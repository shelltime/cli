package model

import (
	"slices"
	"unicode/utf8"
)

// AICodeOtelRequest is the main request to POST /api/v1/cc/otel
// Flat structure without session - resource attributes are embedded in each metric/event
type AICodeOtelRequest struct {
	Host    string             `json:"host"`
	Project string             `json:"project"`
	Source  string             `json:"source,omitempty"` // "claude-code" or "codex" - identifies the CLI source
	Events  []AICodeOtelEvent  `json:"events,omitempty"`
	Metrics []AICodeOtelMetric `json:"metrics,omitempty"`
	Spans   []AICodeOtelSpan   `json:"spans,omitempty"`
}

// AICodeOtelResourceAttributes contains common resource-level attributes
// extracted from OTEL resources and embedded into each metric/event
type AICodeOtelResourceAttributes struct {
	// Standard resource attributes
	SessionID       string
	EventKind       string
	ConversationID  string // Codex uses conversation.id instead of session.id
	UserAccountUUID string
	OrganizationID  string
	TerminalType    string
	AppVersion      string
	ServiceVersion  string
	OSType          string
	OSVersion       string
	HostArch        string
	WSLVersion      string

	// ServiceName is the resource service.name (claude-code, claude-code-desktop, codex_cli_rs, ...).
	// It is the Entrypoint fallback.
	ServiceName string
	// HostName is the resource host.name (sent by Codex). It is the MachineName fallback.
	HostName string
	// Entrypoint is app.entrypoint when it is set on the resource.
	Entrypoint string

	// Additional attributes from data points
	UserID    string // from user.id (hashed identifier)
	UserEmail string // from user.email

	// Custom resource attributes (from OTEL_RESOURCE_ATTRIBUTES)
	UserName    string // from user.name
	MachineName string // from machine.name
	TeamID      string // from team.id
	Pwd         string // from pwd

	// Attributes holds the resource attributes that have no dedicated field (service.name,
	// service.version, wsl.version, env, vcs.*, host.name, custom OTEL_RESOURCE_ATTRIBUTES keys).
	// They are merged into each event's attributes.
	Attributes map[string]any
}

// AICodeOtelEvent represents an event from Claude Code or Codex (api_request, tool_result, etc.)
// with embedded resource attributes for a flat, session-less structure.
//
// Optional counts, costs and flags are pointers so that false and zero values survive omitempty
// (a failed tool call must be sent as "success": false).
type AICodeOtelEvent struct {
	EventID        string `json:"eventId"`
	EventType      string `json:"eventType"`
	Timestamp      int64  `json:"timestamp"`                // unix seconds, kept for older servers
	TimestampMs    int64  `json:"timestampMs,omitempty"`    // unix milliseconds
	EventTimestamp string `json:"eventTimestamp,omitempty"` // ISO 8601 timestamp

	Model               string         `json:"model,omitempty"`
	CostUSD             *float64       `json:"costUsd,omitempty"`
	DurationMs          *int           `json:"durationMs,omitempty"`
	InputTokens         *int           `json:"inputTokens,omitempty"`
	OutputTokens        *int           `json:"outputTokens,omitempty"`
	CacheReadTokens     *int           `json:"cacheReadTokens,omitempty"`
	CacheCreationTokens *int           `json:"cacheCreationTokens,omitempty"`
	ReasoningTokens     *int           `json:"reasoningTokens,omitempty"` // Codex: reasoning output tokens
	ToolName            string         `json:"toolName,omitempty"`
	Success             *bool          `json:"success,omitempty"`
	Decision            string         `json:"decision,omitempty"`
	Source              string         `json:"source,omitempty"`
	Error               string         `json:"error,omitempty"`
	PromptLength        *int           `json:"promptLength,omitempty"`
	Prompt              string         `json:"prompt,omitempty"`
	PromptEncrypted     bool           `json:"promptEncrypted,omitempty"` // Whether prompt is encrypted
	ToolParameters      map[string]any `json:"toolParameters,omitempty"`
	StatusCode          *int           `json:"statusCode,omitempty"`
	Attempt             *int           `json:"attempt,omitempty"`
	Language            string         `json:"language,omitempty"`
	Provider            string         `json:"provider,omitempty"` // Codex: provider (e.g., "openai")

	// Correlation and request details (payload v2)
	PromptID       string `json:"promptId,omitempty"`    // Claude prompt.id
	Sequence       *int64 `json:"sequence,omitempty"`    // Claude event.sequence (0-based)
	RequestID      string `json:"requestId,omitempty"`   // API request id
	Speed          string `json:"speed,omitempty"`       // "fast" / "normal"
	QuerySource    string `json:"querySource,omitempty"` // subsystem that issued the request
	Response       string `json:"response,omitempty"`    // assistant / agent response text
	ResponseLength *int   `json:"responseLength,omitempty"`
	ToolInput      string `json:"toolInput,omitempty"`  // raw tool input (Claude JSON, Codex arguments)
	Entrypoint     string `json:"entrypoint,omitempty"` // app.entrypoint, Codex originator, or service.name

	// Attributes carries every attribute without a dedicated field, so nothing is dropped silently.
	Attributes map[string]any `json:"attributes,omitempty"`

	// Tool call id: Codex call_id, Claude tool_use_id
	CallID string `json:"callId,omitempty"`

	// Codex-specific fields for sse_event
	EventKind  string `json:"eventKind,omitempty"`
	ToolTokens *int   `json:"toolTokens,omitempty"`

	// Codex-specific fields for conversation_starts
	AuthMode              string   `json:"authMode,omitempty"`
	Slug                  string   `json:"slug,omitempty"`
	ContextWindow         *int     `json:"contextWindow,omitempty"`
	ApprovalPolicy        string   `json:"approvalPolicy,omitempty"`
	SandboxPolicy         string   `json:"sandboxPolicy,omitempty"`
	MCPServers            []string `json:"mcpServers,omitempty"`
	Profile               string   `json:"profile,omitempty"`
	ReasoningEnabled      *bool    `json:"reasoningEnabled,omitempty"`
	ReasoningEffort       string   `json:"reasoningEffort,omitempty"`
	ReasoningSummary      string   `json:"reasoningSummary,omitempty"`
	MaxOutputTokens       *int     `json:"maxOutputTokens,omitempty"`
	AutoCompactTokenLimit *int     `json:"autoCompactTokenLimit,omitempty"`

	// Codex-specific fields for tool_result
	ToolArguments map[string]any `json:"toolArguments,omitempty"` // legacy tool_arguments JSON object
	ToolOutput    string         `json:"toolOutput,omitempty"`

	// Embedded resource attributes (previously in session)
	SessionID       string `json:"sessionId,omitempty"`
	ConversationID  string `json:"conversationId,omitempty"` // Codex uses conversationId instead of sessionId
	UserAccountUUID string `json:"userAccountUuid,omitempty"`
	OrganizationID  string `json:"organizationId,omitempty"`
	TerminalType    string `json:"terminalType,omitempty"`
	AppVersion      string `json:"appVersion,omitempty"`
	OSType          string `json:"osType,omitempty"`
	OSVersion       string `json:"osVersion,omitempty"`
	HostArch        string `json:"hostArch,omitempty"`

	// Additional identifiers
	UserID    string `json:"userId,omitempty"`
	UserEmail string `json:"userEmail,omitempty"`

	// Custom resource attributes
	UserName    string `json:"userName,omitempty"`
	MachineName string `json:"machineName,omitempty"`
	TeamID      string `json:"teamId,omitempty"`
	Pwd         string `json:"pwd,omitempty"`

	ClientType string `json:"clientType"` // claude_code, codex (defaults to claude_code)
}

// AICodeOtelMetric represents a metric data point from Claude Code or Codex
// with embedded resource attributes for a flat, session-less structure
type AICodeOtelMetric struct {
	MetricID    string  `json:"metricId"`
	MetricType  string  `json:"metricType"`
	Timestamp   int64   `json:"timestamp"`             // unix seconds, kept for older servers
	TimestampMs int64   `json:"timestampMs,omitempty"` // unix milliseconds
	Value       float64 `json:"value"`
	Model       string  `json:"model,omitempty"`
	TokenType   string  `json:"tokenType,omitempty"`
	LinesType   string  `json:"linesType,omitempty"`
	Tool        string  `json:"tool,omitempty"`
	Decision    string  `json:"decision,omitempty"`
	Language    string  `json:"language,omitempty"`

	// Attributes carries every data point attribute without a dedicated field.
	Attributes map[string]any `json:"attributes,omitempty"`

	// Embedded resource attributes (previously in session)
	SessionID       string `json:"sessionId,omitempty"`
	ConversationID  string `json:"conversationId,omitempty"` // Codex uses conversationId instead of sessionId
	UserAccountUUID string `json:"userAccountUuid,omitempty"`
	OrganizationID  string `json:"organizationId,omitempty"`
	TerminalType    string `json:"terminalType,omitempty"`
	AppVersion      string `json:"appVersion,omitempty"`
	OSType          string `json:"osType,omitempty"`
	OSVersion       string `json:"osVersion,omitempty"`
	HostArch        string `json:"hostArch,omitempty"`

	// Additional identifiers
	UserID    string `json:"userId,omitempty"`
	UserEmail string `json:"userEmail,omitempty"`

	// Custom resource attributes
	UserName    string `json:"userName,omitempty"`
	MachineName string `json:"machineName,omitempty"`
	TeamID      string `json:"teamId,omitempty"`
	Pwd         string `json:"pwd,omitempty"`

	ClientType string `json:"clientType"` // claude_code, codex (defaults to claude_code)
}

// AICodeOtelSpan is one finished span from Claude Code traces (OTEL_TRACES_EXPORTER), such as
// claude_code.interaction, claude_code.llm_request or claude_code.tool.
type AICodeOtelSpan struct {
	TraceID      string `json:"traceId"`                // 32 hex characters
	SpanID       string `json:"spanId"`                 // 16 hex characters
	ParentSpanID string `json:"parentSpanId,omitempty"` // empty for a root span
	Name         string `json:"name"`
	Kind         string `json:"kind,omitempty"` // internal, server, client, producer, consumer

	StartTimeUnixNano int64 `json:"startTimeUnixNano"`
	EndTimeUnixNano   int64 `json:"endTimeUnixNano"`

	StatusCode    string `json:"statusCode,omitempty"` // "ok" or "error"; empty when unset
	StatusMessage string `json:"statusMessage,omitempty"`

	// SessionID is the span's session.id (Codex: conversation.id). Spans of a trace that carry
	// none take it from another span of the same trace in the export.
	SessionID string `json:"sessionId,omitempty"`

	// Attributes holds the span's own attributes without the session identity ones.
	Attributes map[string]any        `json:"attributes,omitempty"`
	Events     []AICodeOtelSpanEvent `json:"events,omitempty"`

	ClientType string `json:"clientType"` // claude-code, codex
}

// AICodeOtelSpanEvent is a timed event inside a span (gen_ai.request.attempt, tool.output).
type AICodeOtelSpanEvent struct {
	Name         string         `json:"name"`
	TimeUnixNano int64          `json:"timeUnixNano"`
	Attributes   map[string]any `json:"attributes,omitempty"`
}

// AICodeOtelResponse is the response from POST /api/v1/cc/otel
type AICodeOtelResponse struct {
	Success          bool   `json:"success"`
	EventsProcessed  int    `json:"eventsProcessed"`
	MetricsProcessed int    `json:"metricsProcessed"`
	SpansProcessed   int    `json:"spansProcessed"`
	Message          string `json:"message,omitempty"`
}

// AICodeOtelIDPrefix marks event and metric ids derived from the OTLP payload itself, so an
// exporter retry produces the same id and the server can de-duplicate it (like backfill's bf1:).
const AICodeOtelIDPrefix = "ot1:"

// Limits applied to what the daemon forwards.
const (
	// AICodeOtelMaxTextBytes caps large text fields (tool input/output, responses).
	AICodeOtelMaxTextBytes = 64 << 10
	// AICodeOtelMaxAttributeBytes caps each string value in the attributes catch-all.
	AICodeOtelMaxAttributeBytes = 2 << 10
	// AICodeOtelMaxLongAttributeBytes caps the few long texts kept in the attributes (a Codex
	// guardian_assessment rationale). The server keeps an event's attributes only while their
	// JSON is within 64 KB, so this leaves room for the rest.
	AICodeOtelMaxLongAttributeBytes = 16 << 10
	// AICodeOtelMaxAttributes caps the number of keys in the attributes catch-all.
	AICodeOtelMaxAttributes = 64
	// AICodeOtelMaxRequestBytes bounds the JSON body of one POST /api/v1/cc/otel request.
	AICodeOtelMaxRequestBytes = 8 << 20
	// AICodeOtelMaxSpanEvents caps the events kept per span.
	AICodeOtelMaxSpanEvents = 32
)

// AICodeOtelDroppedEvents lists event names (without the claude_code./codex. prefix) that the
// daemon never forwards: opt-in, very large payloads with no use on ShellTime.
var AICodeOtelDroppedEvents = []string{
	"api_request_body",
	"api_response_body",
	"system_prompt",
}

// IsDroppedAICodeOtelEvent reports whether an event name (prefix already stripped) is dropped.
func IsDroppedAICodeOtelEvent(name string) bool {
	return slices.Contains(AICodeOtelDroppedEvents, name)
}

// OTEL source identifiers
const (
	AICodeOtelSourceClaudeCode = "claude-code"
	AICodeOtelSourceCodex      = "codex"
	// AICodeOtelSourceGrokBuild maps Grok Build (formerly Cursor) OTEL streams onto the
	// stable server client_type ("cursor") so historical Cursor and new Grok Build sessions unify.
	AICodeOtelSourceGrokBuild = "cursor"
)

// AI Code OTEL metric types (shared between Claude Code, Codex, and Grok Build)
const (
	AICodeMetricSessionCount         = "session_count"
	AICodeMetricLinesOfCodeCount     = "lines_of_code_count"
	AICodeMetricPullRequestCount     = "pull_request_count"
	AICodeMetricCommitCount          = "commit_count"
	AICodeMetricCostUsage            = "cost_usage"
	AICodeMetricTokenUsage           = "token_usage"
	AICodeMetricCodeEditToolDecision = "code_edit_tool_decision"
	AICodeMetricActiveTimeTotal      = "active_time_total"
)

// AI Code OTEL event types (shared between Claude Code, Codex, and Grok Build)
const (
	AICodeEventUserPrompt         = "user_prompt"
	AICodeEventToolResult         = "tool_result"
	AICodeEventApiRequest         = "api_request"
	AICodeEventApiError           = "api_error"
	AICodeEventToolDecision       = "tool_decision"
	AICodeEventExecCommand        = "exec_command"        // Codex: shell command execution
	AICodeEventConversationStarts = "conversation_starts" // Codex: conversation/session start
	AICodeEventSSEEvent           = "sse_event"           // Codex: SSE streaming event
	AICodeEventGuardianAssessment = "guardian_assessment" // Codex: automated approval review (opt-in)
	AICodeEventSkillInvocation    = "skill_invocation"    // Codex: skill injected or used

	AICodeEventAssistantResponse = "assistant_response" // Claude & Grok Build: assistant response text
	AICodeEventAgentResponse     = "agent_response"     // Codex: final agent response text
	AICodeEventTurnCost          = "turn_cost"          // Codex: estimated cost of a turn

	AICodeEventSessionStart  = "session_start"  // Grok Build: session start
	AICodeEventSessionEnd    = "session_end"    // Grok Build: session end
	AICodeEventTurnCompleted = "turn_completed" // Grok Build: turn finished
	AICodeEventSubagent      = "subagent"       // Grok Build: subagent launched/completed
	AICodeEventModelSwitched = "model_switched" // Grok Build: model switch
)

// AICodeSSEEventKindCompleted is the kind of the Codex sse_event that carries one model response's
// usage: input_token_count (cache reads and writes included), cached_token_count,
// cache_write_token_count, output_token_count (reasoning included), reasoning_token_count.
const AICodeSSEEventKindCompleted = "response.completed"

// Token types for AICodeMetricTokenUsage
const (
	AICodeTokenTypeInput         = "input"
	AICodeTokenTypeOutput        = "output"
	AICodeTokenTypeCacheRead     = "cacheRead"
	AICodeTokenTypeCacheCreation = "cacheCreation"
	AICodeTokenTypeReasoning     = "reasoning"
)

// Lines types for AICodeMetricLinesOfCodeCount
const (
	AICodeLinesTypeAdded   = "added"
	AICodeLinesTypeRemoved = "removed"
)

// CapAICodeText truncates s to at most maxBytes without splitting a UTF-8 character.
func CapAICodeText(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
