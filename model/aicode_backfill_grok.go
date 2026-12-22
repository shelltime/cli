package model

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const grokCostUsdTicksPerDollar = 1e10

// GrokSessionRoots returns the directories holding local Grok Build TUI sessions:
// <GROK_HOME>/sessions (or ~/.grok/sessions when GROK_HOME is unset).
func GrokSessionRoots() []string {
	homes := splitPathList(os.Getenv("GROK_HOME"))
	if len(homes) == 0 {
		home, _ := os.UserHomeDir()
		if home == "" {
			return nil
		}
		homes = []string{filepath.Join(home, ".grok")}
	}
	roots := make([]string, 0, len(homes))
	for _, h := range homes {
		roots = append(roots, filepath.Join(h, "sessions"))
	}
	return roots
}

type grokSessionSummary struct {
	ID              string         `json:"id"`
	SessionID       string         `json:"sessionId"`
	SessionIDSnake  string         `json:"session_id"`
	Title           string         `json:"title"`
	Cwd             string         `json:"cwd"`
	WorkspaceRoot   string         `json:"workspaceRoot"`
	WorkspaceSnake  string         `json:"workspace_root"`
	Model           string         `json:"model"`
	CreatedAt       any            `json:"createdAt"`
	CreatedAtSnake  any            `json:"created_at"`
	StartedAt       any            `json:"startedAt"`
	UpdatedAt       any            `json:"updatedAt"`
	UpdatedAtSnake  any            `json:"updated_at"`
	Usage           *grokUsageBody `json:"usage"`
	TokenUsage      *grokUsageBody `json:"tokenUsage"`
	Tokens          *grokUsageBody `json:"tokens"`
	CostUsdTicks    *int64         `json:"costUsdTicks"`
	CostUsd         *float64       `json:"costUsd"`
	CostUsdSnake    *float64       `json:"cost_usd"`
	InputTokens     *int           `json:"inputTokens"`
	OutputTokens    *int           `json:"outputTokens"`
	ReasoningTokens *int           `json:"reasoningTokens"`
	CacheReadTokens *int           `json:"cacheReadTokens"`
}

type grokUsageBody struct {
	InputTokens         *int     `json:"inputTokens"`
	InputSnake          *int     `json:"input_tokens"`
	OutputTokens        *int     `json:"outputTokens"`
	OutputSnake         *int     `json:"output_tokens"`
	ReasoningTokens     *int     `json:"reasoningTokens"`
	ReasoningSnake      *int     `json:"reasoning_tokens"`
	CacheReadTokens     *int     `json:"cacheReadTokens"`
	CacheReadSnake      *int     `json:"cache_read_tokens"`
	CacheCreationTokens *int     `json:"cacheCreationTokens"`
	CacheCreationSnake  *int     `json:"cache_creation_tokens"`
	CostUsdTicks        *int64   `json:"costUsdTicks"`
	CostUsd             *float64 `json:"costUsd"`
	CostUsdSnake        *float64 `json:"cost_usd"`
	Model               string   `json:"model"`
}

func (u *grokUsageBody) input() *int {
	if u == nil {
		return nil
	}
	if u.InputTokens != nil {
		return u.InputTokens
	}
	return u.InputSnake
}

func (u *grokUsageBody) output() *int {
	if u == nil {
		return nil
	}
	if u.OutputTokens != nil {
		return u.OutputTokens
	}
	return u.OutputSnake
}

func (u *grokUsageBody) reasoning() *int {
	if u == nil {
		return nil
	}
	if u.ReasoningTokens != nil {
		return u.ReasoningTokens
	}
	return u.ReasoningSnake
}

func (u *grokUsageBody) cacheRead() *int {
	if u == nil {
		return nil
	}
	if u.CacheReadTokens != nil {
		return u.CacheReadTokens
	}
	return u.CacheReadSnake
}

func (u *grokUsageBody) cacheCreation() *int {
	if u == nil {
		return nil
	}
	if u.CacheCreationTokens != nil {
		return u.CacheCreationTokens
	}
	return u.CacheCreationSnake
}

func (u *grokUsageBody) costUSD() *float64 {
	if u == nil {
		return nil
	}
	if u.CostUsd != nil {
		return new(*u.CostUsd)
	}
	if u.CostUsdSnake != nil {
		return new(*u.CostUsdSnake)
	}
	if u.CostUsdTicks != nil && *u.CostUsdTicks > 0 {
		return new(float64(*u.CostUsdTicks) / grokCostUsdTicksPerDollar)
	}
	return nil
}

func (u *grokUsageBody) hasAnyTokens() bool {
	if u == nil {
		return false
	}
	return nonZeroIntPtr(u.input()) || nonZeroIntPtr(u.output()) ||
		nonZeroIntPtr(u.reasoning()) || nonZeroIntPtr(u.cacheRead()) ||
		nonZeroIntPtr(u.cacheCreation())
}

func nonZeroIntPtr(p *int) bool {
	return p != nil && *p > 0
}

// ParseGrokSessions scans local Grok Build TUI session directories under roots and converts
// them into BackfillSessions with ClientType = AICodeClientCursor.
func ParseGrokSessions(roots []string, opts BackfillOptions) (*BackfillParseResult, error) {
	result := &BackfillParseResult{}
	machine := currentBackfillMachine()
	seenSessions := make(map[string]*BackfillSession)

	for _, root := range roots {
		groupEntries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, groupEntry := range groupEntries {
			if !groupEntry.IsDir() {
				continue
			}
			groupDir := filepath.Join(root, groupEntry.Name())
			groupCwd := readGrokGroupCwd(groupDir, groupEntry.Name())

			// Support both <root>/<group>/<session-id>/... and direct <root>/<session-id>/...
			if hasGrokSessionFiles(groupDir) {
				if sess, files, bad := parseGrokSessionDir(groupDir, groupEntry.Name(), groupCwd, machine, opts); sess != nil {
					result.Files += files
					result.BadLines += bad
					seenSessions[sess.ID] = sess
				} else {
					result.Files += files
					result.BadLines += bad
				}
				continue
			}

			sessionEntries, err := os.ReadDir(groupDir)
			if err != nil {
				continue
			}
			for _, sessionEntry := range sessionEntries {
				if !sessionEntry.IsDir() {
					continue
				}
				sessionDir := filepath.Join(groupDir, sessionEntry.Name())
				if !hasGrokSessionFiles(sessionDir) {
					continue
				}
				sess, files, bad := parseGrokSessionDir(sessionDir, sessionEntry.Name(), groupCwd, machine, opts)
				result.Files += files
				result.BadLines += bad
				if sess != nil {
					seenSessions[sess.ID] = sess
				}
			}
		}
	}

	sessions := make([]*BackfillSession, 0, len(seenSessions))
	for _, s := range seenSessions {
		finalizeBackfillSession(s)
		sessions = append(sessions, s)
	}
	sort.Slice(sessions, func(i, j int) bool {
		if !sessions[i].Start.Equal(sessions[j].Start) {
			return sessions[i].Start.Before(sessions[j].Start)
		}
		return sessions[i].ID < sessions[j].ID
	})
	result.Sessions = sessions
	return result, nil
}

func hasGrokSessionFiles(dir string) bool {
	for _, name := range []string{"summary.json", "updates.jsonl"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func readGrokGroupCwd(groupDir, slug string) string {
	if raw, err := os.ReadFile(filepath.Join(groupDir, ".cwd")); err == nil {
		if cwd := strings.TrimSpace(string(raw)); cwd != "" {
			return cwd
		}
	}
	if decoded, err := url.PathUnescape(slug); err == nil && strings.HasPrefix(decoded, "/") {
		return decoded
	}
	return ""
}

func parseGrokSessionDir(dir, dirName, groupCwd string, machine backfillMachine, opts BackfillOptions) (*BackfillSession, int, int) {
	files := 0
	badLines := 0

	var summary grokSessionSummary
	var summaryTime time.Time
	summaryPath := filepath.Join(dir, "summary.json")
	if data, err := os.ReadFile(summaryPath); err == nil {
		files++
		if err := json.Unmarshal(data, &summary); err != nil {
			badLines++
		}
		if info, statErr := os.Stat(summaryPath); statErr == nil {
			summaryTime = info.ModTime().UTC()
		}
	}

	sessionID := firstNonEmptyGrok(summary.ID, summary.SessionID, summary.SessionIDSnake, dirName)
	cwd := firstNonEmptyGrok(summary.Cwd, summary.WorkspaceRoot, summary.WorkspaceSnake, groupCwd)
	defaultModel := strings.TrimSpace(summary.Model)
	defaultTime := firstGrokTime(summary.UpdatedAt, summary.UpdatedAtSnake, summary.CreatedAt, summary.CreatedAtSnake, summary.StartedAt)
	if defaultTime.IsZero() {
		defaultTime = summaryTime
	}

	var events []AICodeBackfillEvent
	hasUsageEvent := false
	updatesPath := filepath.Join(dir, "updates.jsonl")
	if f, err := os.Open(updatesPath); err == nil {
		files++
		if defaultTime.IsZero() {
			if info, statErr := f.Stat(); statErr == nil {
				defaultTime = info.ModTime().UTC()
			}
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(line), &raw); err != nil {
				badLines++
				continue
			}
			ev, isUsage := parseGrokUpdateLine(raw, sessionID, cwd, defaultModel, defaultTime, lineNo, machine, opts)
			if ev != nil {
				events = append(events, *ev)
				if isUsage {
					hasUsageEvent = true
				}
			}
		}
		_ = f.Close()
	}

	// If updates.jsonl didn't contain per-turn usage, fall back to summary.json aggregate usage.
	if !hasUsageEvent {
		usage := grokSummaryUsage(&summary)
		if usage != nil && (usage.hasAnyTokens() || usage.costUSD() != nil) {
			ts := defaultTime
			if ts.IsZero() {
				ts = time.Now().UTC()
			}
			ev := newBackfillEvent(AICodeClientCursor, AICodeEventApiRequest, grokBackfillEventID(sessionID, "summary"), sessionID, ts)
			machine.apply(&ev)
			ev.Pwd = cwd
			ev.Model = firstNonEmptyGrok(usage.Model, defaultModel)
			ev.InputTokens = usage.input()
			ev.OutputTokens = usage.output()
			ev.ReasoningTokens = usage.reasoning()
			ev.CacheReadTokens = usage.cacheRead()
			ev.CacheCreationTokens = usage.cacheCreation()
			ev.CostUSD = usage.costUSD()
			events = append(events, ev)
		}
	}

	if len(events) == 0 {
		return nil, files, badLines
	}

	return &BackfillSession{
		ID:         sessionID,
		ClientType: AICodeClientCursor,
		Events:     events,
	}, files, badLines
}

func grokSummaryUsage(s *grokSessionSummary) *grokUsageBody {
	if s == nil {
		return nil
	}
	var base grokUsageBody
	for _, candidate := range []*grokUsageBody{s.Usage, s.TokenUsage, s.Tokens} {
		if candidate != nil {
			base = *candidate
			break
		}
	}
	if base.InputTokens == nil && base.InputSnake == nil {
		base.InputTokens = s.InputTokens
	}
	if base.OutputTokens == nil && base.OutputSnake == nil {
		base.OutputTokens = s.OutputTokens
	}
	if base.ReasoningTokens == nil && base.ReasoningSnake == nil {
		base.ReasoningTokens = s.ReasoningTokens
	}
	if base.CacheReadTokens == nil && base.CacheReadSnake == nil {
		base.CacheReadTokens = s.CacheReadTokens
	}
	if base.CostUsd == nil && base.CostUsdSnake == nil && base.CostUsdTicks == nil {
		base.CostUsd = s.CostUsd
		base.CostUsdSnake = s.CostUsdSnake
		base.CostUsdTicks = s.CostUsdTicks
	}
	return &base
}

func parseGrokUpdateLine(raw map[string]any, sessionID, cwd, defaultModel string, defaultTime time.Time, lineNo int, machine backfillMachine, opts BackfillOptions) (*AICodeBackfillEvent, bool) {
	ts := firstGrokTime(raw["timestamp"], raw["createdAt"], raw["created_at"], raw["time"], raw["ts"])
	if ts.IsZero() {
		ts = defaultTime
	}
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	// Check for usage block (nested under usage/tokenUsage or top-level token fields)
	usage := extractGrokUsageFromMap(raw)
	if usage != nil && (usage.hasAnyTokens() || usage.costUSD() != nil) {
		ev := newBackfillEvent(AICodeClientCursor, AICodeEventApiRequest, grokBackfillEventID(sessionID, fmt.Sprintf("u:%d", lineNo)), sessionID, ts)
		machine.apply(&ev)
		ev.Pwd = firstNonEmptyGrok(grokString(raw["cwd"]), cwd)
		ev.Model = firstNonEmptyGrok(grokString(raw["model"]), usage.Model, defaultModel)
		ev.InputTokens = usage.input()
		ev.OutputTokens = usage.output()
		ev.ReasoningTokens = usage.reasoning()
		ev.CacheReadTokens = usage.cacheRead()
		ev.CacheCreationTokens = usage.cacheCreation()
		ev.CostUSD = usage.costUSD()
		return &ev, true
	}

	// Check for user prompt line
	kind := strings.ToLower(firstNonEmptyGrok(grokString(raw["type"]), grokString(raw["kind"]), grokString(raw["event"]), grokString(raw["role"])))
	if kind == "user" || kind == "user_prompt" || kind == "prompt" {
		prompt := firstNonEmptyGrok(grokString(raw["prompt"]), grokString(raw["content"]), grokString(raw["text"]))
		if prompt != "" {
			ev := newBackfillEvent(AICodeClientCursor, AICodeEventUserPrompt, grokBackfillEventID(sessionID, fmt.Sprintf("p:%d", lineNo)), sessionID, ts)
			machine.apply(&ev)
			ev.Pwd = firstNonEmptyGrok(grokString(raw["cwd"]), cwd)
			ev.Model = firstNonEmptyGrok(grokString(raw["model"]), defaultModel)
			promptLen := len(prompt)
			ev.PromptLength = &promptLen
			if !opts.NoPrompts {
				ev.Prompt = CapAICodeText(prompt, AICodeOtelMaxTextBytes)
			}
			return &ev, false
		}
	}

	return nil, false
}

func extractGrokUsageFromMap(raw map[string]any) *grokUsageBody {
	for _, key := range []string{"usage", "tokenUsage", "token_usage", "tokens"} {
		if sub, ok := raw[key]; ok && sub != nil {
			if buf, err := json.Marshal(sub); err == nil {
				var body grokUsageBody
				if json.Unmarshal(buf, &body) == nil {
					return &body
				}
			}
		}
	}
	if buf, err := json.Marshal(raw); err == nil {
		var body grokUsageBody
		if json.Unmarshal(buf, &body) == nil && (body.hasAnyTokens() || body.costUSD() != nil) {
			return &body
		}
	}
	return nil
}

func grokBackfillEventID(sessionID, suffix string) string {
	sum := sha256.Sum256([]byte("grok-local:" + sessionID + ":" + suffix))
	return "grok-" + hex.EncodeToString(sum[:16])
}

func firstNonEmptyGrok(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func grokString(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func firstGrokTime(values ...any) time.Time {
	for _, v := range values {
		if t := parseGrokTime(v); !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

func parseGrokTime(v any) time.Time {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return time.Time{}
		}
		if parsed, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return parsed.UTC()
		}
		if parsed, err := time.Parse(time.RFC3339, s); err == nil {
			return parsed.UTC()
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			return grokUnixToTime(n)
		}
	case float64:
		if t > 0 {
			return grokUnixToTime(int64(t))
		}
	case int64:
		if t > 0 {
			return grokUnixToTime(t)
		}
	}
	return time.Time{}
}

func grokUnixToTime(n int64) time.Time {
	if n > 1e12 {
		return time.UnixMilli(n).UTC()
	}
	return time.Unix(n, 0).UTC()
}
