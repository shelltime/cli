package agenthook

import (
	"encoding/json"
	"strings"
)

// Cursor's hook events (a project's .cursor/hooks.json), as registered by
// `shelltime cursor install`.
const (
	CursorBeforeSubmitPrompt = "beforeSubmitPrompt"
	CursorPostToolUse        = "postToolUse"
	CursorPostToolUseFailure = "postToolUseFailure"
	CursorAfterAgentResponse = "afterAgentResponse"
	CursorStop               = "stop"
	CursorSessionStart       = "sessionStart"
	CursorSessionEnd         = "sessionEnd"
)

// CursorEvents lists the Cursor hook events ShellTime registers, in the order they are
// written.
var CursorEvents = []string{
	CursorBeforeSubmitPrompt,
	CursorPostToolUse,
	CursorPostToolUseFailure,
	CursorAfterAgentResponse,
	CursorStop,
	CursorSessionStart,
	CursorSessionEnd,
}

// normalizeCursor maps a Grok Build / Cursor hook payload (snake_case or camelCase) onto ev.
func normalizeCursor(ev *Event, event string, p payload, getenv func(string) string) {
	ev.Surface = cursorSurface(getenv)
	// Tool events sometimes come with an empty conversation_id; the daemon fills it in
	ev.SessionID = firstNonEmptyStr(
		p.str("conversation_id"),
		p.str("session_id"),
		p.str("sessionId"),
		getenv("GROK_SESSION_ID"),
	)
	ev.Model = firstNonEmptyStr(p.str("model"), p.str("model_id"), p.str("modelId"))
	ev.Workspace = firstWorkspace(
		p.strs("workspace_roots"),
		p.str("workspaceRoot"),
		p.str("cwd"),
		getenv("GROK_WORKSPACE_ROOT"),
		getenv("CURSOR_PROJECT_DIR"),
	)
	p.setStringMetadata(ev, "cursor_version", "cursor_version")
	p.setStringMetadata(ev, "generation_id", "generation_id")
	p.setStringMetadata(ev, "model_id", "model_id")
	// A remote workspace may be a cloud agent's VM or one of the user's SSH hosts, so this is
	// kept apart from the cloud signals
	if getenv(cursorCodeRemoteEnvVar) == "true" {
		ev.SetMetadata("remote_workspace", true)
	}

	toolName := firstNonEmptyStr(p.str("tool_name"), p.str("toolName"))
	toolInputRaw := p["tool_input"]
	if len(toolInputRaw) == 0 {
		toolInputRaw = p["toolInput"]
	}

	switch strings.ToLower(event) {
	case strings.ToLower(CursorBeforeSubmitPrompt), "userpromptsubmit":
		ev.EventType = EventPromptSubmit
		ev.Prompt = p.str("prompt")
		if paths := cursorAttachmentPaths(p); len(paths) > 0 {
			ev.SetMetadata("attachments", paths)
		}
	case strings.ToLower(CursorPostToolUse):
		ev.EventType = EventToolUse
		ev.Status = StatusOK
		applyToolInput(ev, toolName, toolInputRaw)
		if d, ok := p.number("duration"); ok {
			ev.DurationMs = durationMs(d, true)
		} else if d, ok := p.number("durationMs"); ok {
			ev.DurationMs = durationMs(d, true)
		}
		p.setStringMetadata(ev, "tool_use_id", "tool_use_id")
		if _, ok := ev.Metadata["tool_use_id"]; !ok {
			p.setStringMetadata(ev, "toolUseId", "tool_use_id")
		}
		// tool_output is never collected: it can be large and hold anything the tool read.
		// For PR-creating tool calls we only extract normalized PR URLs for the daemon to link.
		if isPRCreateToolCall(ev.ToolName, ev.Command) {
			ev.PullRequestURLs = extractCursorToolPRURLs(p)
		}
	case strings.ToLower(CursorPostToolUseFailure):
		ev.EventType = EventToolFailure
		applyToolInput(ev, toolName, toolInputRaw)
		ev.Status = p.str("failure_type")
		if ev.Status == "" {
			ev.Status = StatusError
		}
		ev.Error = firstNonEmptyStr(p.text("error_message"), p.text("errorMessage"), p.text("error"))
		if d, ok := p.number("duration"); ok {
			ev.DurationMs = durationMs(d, true)
		} else if d, ok := p.number("durationMs"); ok {
			ev.DurationMs = durationMs(d, true)
		}
		p.setStringMetadata(ev, "tool_use_id", "tool_use_id")
		if _, ok := ev.Metadata["tool_use_id"]; !ok {
			p.setStringMetadata(ev, "toolUseId", "tool_use_id")
		}
		p.setStringMetadata(ev, "failure_type", "failure_type")
		p.setBoolMetadata(ev, "is_interrupt", "is_interrupt")
	case strings.ToLower(CursorAfterAgentResponse):
		ev.EventType = EventAgentResponse
		ev.Response = firstNonEmptyStr(p.str("text"), p.str("response"))
	case strings.ToLower(CursorStop):
		ev.EventType = EventStop
		ev.Status = p.str("status")
		p.setNumberMetadata(ev, "loop_count", "loop_count")
		// Cursor reports the same turn token counts on both afterAgentResponse and stop
		// for a given generation_id; read them only on stop so a turn is never counted twice.
		applyCursorTokenUsage(ev, p)
	case strings.ToLower(CursorSessionStart):
		ev.EventType = EventSessionStart
		p.setBoolMetadata(ev, "is_background_agent", "is_background_agent")
		p.setStringMetadata(ev, "composer_mode", "composer_mode")
	case strings.ToLower(CursorSessionEnd):
		ev.EventType = EventSessionEnd
		ev.Status = p.str("final_status")
		ev.Error = firstNonEmptyStr(p.text("error_message"), p.text("errorMessage"))
		p.setStringMetadata(ev, "reason", "reason")
		p.setNumberMetadata(ev, "duration_ms", "duration_ms")
	default:
		ev.EventType = EventOther
	}
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// applyCursorTokenUsage extracts Cursor's per-turn token counts from a stop payload.
// Cursor's input_tokens includes cache_read_tokens and cache_write_tokens, so uncached input
// is computed as max(0, input_tokens - cache_read_tokens - cache_write_tokens).
func applyCursorTokenUsage(ev *Event, p payload) {
	cacheRead, hasCacheRead := p.nonNegInt("cache_read_tokens")
	cacheWrite, hasCacheWrite := firstNonNegInt(p, "cache_write_tokens", "cache_creation_tokens", "cache_creation_input_tokens")
	rawInput, hasInput := p.nonNegInt("input_tokens")
	output, hasOutput := p.nonNegInt("output_tokens")
	reasoning, hasReasoning := p.nonNegInt("reasoning_tokens")

	if hasInput {
		uncached := max(rawInput-cacheRead-cacheWrite, 0)
		ev.InputTokens = new(uncached)
	}
	if hasOutput {
		ev.OutputTokens = new(output)
	}
	if hasCacheRead {
		ev.CacheReadTokens = new(cacheRead)
	}
	if hasCacheWrite {
		ev.CacheCreationTokens = new(cacheWrite)
	}
	if hasReasoning {
		ev.ReasoningTokens = new(reasoning)
	}
}

func firstNonNegInt(p payload, keys ...string) (int, bool) {
	for _, k := range keys {
		if v, ok := p.nonNegInt(k); ok {
			return v, true
		}
	}
	return 0, false
}

// cursorSurface guesses whether a Cursor hook runs in the IDE or in cursor-agent. Cursor
// names neither, so this is a heuristic: the IDE is a VS Code fork and passes VS Code's
// environment to the commands it runs, which the CLI doesn't.
func cursorSurface(getenv func(string) string) string {
	for _, key := range []string{"VSCODE_PID", "VSCODE_IPC_HOOK", "VSCODE_CWD"} {
		if getenv(key) != "" {
			return SurfaceIDE
		}
	}
	return SurfaceCLI
}

func cursorAttachmentPaths(p payload) []string {
	raw, ok := p["attachments"]
	if !ok {
		return nil
	}
	var attachments []json.RawMessage
	if err := json.Unmarshal(raw, &attachments); err != nil {
		return nil
	}
	var paths []string
	for _, item := range attachments {
		var a payload
		if json.Unmarshal(item, &a) != nil {
			continue
		}
		if path := a.str("file_path"); path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}
