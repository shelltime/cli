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
	homes := GrokHomes()
	roots := make([]string, 0, len(homes))
	for _, h := range homes {
		roots = append(roots, filepath.Join(h, "sessions"))
	}
	return roots
}

// grokSessionSummary is summary.json. Official files store the id and cwd under
// info, the model in current_model_id, and no token totals (those live in usage.json).
type grokSessionSummary struct {
	Info            grokSessionInfo `json:"info"`
	ID              string          `json:"id"`
	SessionID       string          `json:"sessionId"`
	SessionIDSnake  string          `json:"session_id"`
	Cwd             string          `json:"cwd"`
	WorkspaceRoot   string          `json:"workspaceRoot"`
	WorkspaceSnake  string          `json:"workspace_root"`
	Model           string          `json:"model"`
	CurrentModelID  any             `json:"current_model_id"`
	CurrentModelCam any             `json:"currentModelId"`
	CreatedAt       any             `json:"createdAt"`
	CreatedAtSnake  any             `json:"created_at"`
	UpdatedAt       any             `json:"updatedAt"`
	UpdatedAtSnake  any             `json:"updated_at"`
	Usage           *grokUsageBody  `json:"usage"`
	TokenUsage      *grokUsageBody  `json:"tokenUsage"`
	Tokens          *grokUsageBody  `json:"tokens"`
	CostUsdTicks    *int64          `json:"costUsdTicks"`
	CostUsd         *float64        `json:"costUsd"`
	CostUsdSnake    *float64        `json:"cost_usd"`
	InputTokens     *int            `json:"inputTokens"`
	OutputTokens    *int            `json:"outputTokens"`
	ReasoningTokens *int            `json:"reasoningTokens"`
	CacheReadTokens *int            `json:"cacheReadTokens"`
}

type grokSessionInfo struct {
	ID  string `json:"id"`
	Cwd string `json:"cwd"`
}

func (s *grokSessionSummary) cwd() string {
	return firstNonEmptyGrok(s.Info.Cwd, s.Cwd, s.WorkspaceRoot, s.WorkspaceSnake)
}

// grokUsageFile is usage.json (SessionUsageFile): session totals plus per-turn deltas.
type grokUsageFile struct {
	SessionID string          `json:"sessionId"`
	UpdatedAt string          `json:"updatedAt"`
	Session   grokUsageBody   `json:"session"`
	Turns     []grokUsageTurn `json:"turns"`
}

type grokUsageTurn struct {
	TurnNumber int    `json:"turnNumber"`
	EndedAt    string `json:"endedAt"`
	grokUsageBody
}

type grokUsageBody struct {
	InputTokens         *int     `json:"inputTokens"`
	InputSnake          *int     `json:"input_tokens"`
	OutputTokens        *int     `json:"outputTokens"`
	OutputSnake         *int     `json:"output_tokens"`
	ReasoningTokens     *int     `json:"reasoningTokens"`
	ReasoningSnake      *int     `json:"reasoning_tokens"`
	CacheReadTokens     *int     `json:"cacheReadTokens"`
	CachedReadTokens    *int     `json:"cachedReadTokens"`
	CacheReadSnake      *int     `json:"cache_read_tokens"`
	CacheCreationTokens *int     `json:"cacheCreationTokens"`
	CacheCreationSnake  *int     `json:"cache_creation_tokens"`
	CostUsdTicks        *int64   `json:"costUsdTicks"`
	CostUsd             *float64 `json:"costUsd"`
	CostUsdSnake        *float64 `json:"cost_usd"`
	Model               string   `json:"model"`
	PrimaryModelID      string   `json:"primaryModelId"`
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
	if u.CachedReadTokens != nil {
		return u.CachedReadTokens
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

func (u *grokUsageBody) modelID() string {
	if u == nil {
		return ""
	}
	return firstNonEmptyGrok(u.PrimaryModelID, u.Model)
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
		groupEntries, _ := os.ReadDir(root)
		for _, groupEntry := range groupEntries {
			if !groupEntry.IsDir() {
				continue
			}
			groupDir := filepath.Join(root, groupEntry.Name())
			groupCwd := readGrokGroupCwd(groupDir, groupEntry.Name())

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
		parseGrokUnifiedSessions(root, seenSessions, machine, opts, result)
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

// GrokSessionCwd returns the working directory of the session under roots, or "" when no root
// holds it: <root>/<url-encoded cwd>/<session id>/, a session directly under root whose
// summary.json names its folder, or a 2.x session next to root.
func GrokSessionCwd(roots []string, sessionID string) string {
	if sessionID == "" || sessionID == "." || sessionID == ".." || strings.ContainsAny(sessionID, `/\`) {
		return ""
	}
	for _, root := range roots {
		if meta, ok := readGrokUnifiedMeta(filepath.Join(grokUnifiedSessionsDir(root), sessionID)); ok && meta.cwd() != "" {
			return meta.cwd()
		}
		if raw, err := os.ReadFile(filepath.Join(root, sessionID, "summary.json")); err == nil {
			var summary grokSessionSummary
			if json.Unmarshal(raw, &summary) == nil && summary.cwd() != "" {
				return summary.cwd()
			}
		}
		groups, _ := os.ReadDir(root)
		for _, group := range groups {
			groupDir := filepath.Join(root, group.Name())
			if info, err := os.Stat(filepath.Join(groupDir, sessionID)); err != nil || !info.IsDir() {
				continue
			}
			if cwd := readGrokGroupCwd(groupDir, group.Name()); cwd != "" {
				return cwd
			}
		}
	}
	return ""
}

// UncachedInputTokens takes the cache reads and writes out of an input count that includes them.
// Grok Build counts that way (its totalTokens is input + output), while the server reads the
// cursor client type's input as uncached and adds and prices the cache tokens on top.
func UncachedInputTokens(input, cacheRead, cacheCreation *int) *int {
	if input == nil {
		return nil
	}
	uncached := *input
	for _, cached := range []*int{cacheRead, cacheCreation} {
		if cached != nil {
			uncached -= *cached
		}
	}
	return new(max(uncached, 0))
}

func hasGrokSessionFiles(dir string) bool {
	for _, name := range []string{"summary.json", "updates.jsonl", "usage.json"} {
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

	sessionID := firstNonEmptyGrok(summary.Info.ID, summary.ID, summary.SessionID, summary.SessionIDSnake, dirName)
	cwd := firstNonEmptyGrok(summary.cwd(), groupCwd)
	defaultModel := firstNonEmptyGrok(grokModelString(summary.CurrentModelID), grokModelString(summary.CurrentModelCam), summary.Model)
	defaultTime := firstGrokTime(summary.UpdatedAt, summary.UpdatedAtSnake, summary.CreatedAt, summary.CreatedAtSnake)
	if defaultTime.IsZero() {
		defaultTime = summaryTime
	}

	var events []AICodeBackfillEvent
	hasUsageEvent := false

	usagePath := filepath.Join(dir, "usage.json")
	if data, err := os.ReadFile(usagePath); err == nil {
		files++
		var usage grokUsageFile
		if err := json.Unmarshal(data, &usage); err != nil {
			badLines++
		} else {
			if usage.SessionID != "" && sessionID == dirName {
				sessionID = usage.SessionID
			}
			if defaultModel == "" {
				defaultModel = usage.Session.modelID()
			}
			usageEvents := grokUsageEvents(usage, sessionID, cwd, defaultModel, defaultTime, machine)
			if len(usageEvents) > 0 {
				events = append(events, usageEvents...)
				hasUsageEvent = true
			}
		}
	}

	updatesPath := filepath.Join(dir, "updates.jsonl")
	if f, err := os.Open(updatesPath); err == nil {
		files++
		if defaultTime.IsZero() {
			if info, statErr := f.Stat(); statErr == nil {
				defaultTime = info.ModTime().UTC()
			}
		}
		promptEvents, bad := parseGrokUpdates(f, sessionID, cwd, defaultModel, defaultTime, machine, opts)
		badLines += bad
		events = append(events, promptEvents...)
		// Legacy flat lines can still carry per-turn usage when usage.json is absent.
		if !hasUsageEvent {
			if _, err := f.Seek(0, 0); err == nil {
				legacy, legacyBad := parseGrokLegacyUsage(f, sessionID, cwd, defaultModel, defaultTime, machine)
				badLines += legacyBad
				if len(legacy) > 0 {
					events = append(events, legacy...)
					hasUsageEvent = true
				}
			}
		}
		_ = f.Close()
	}

	if !hasUsageEvent {
		usage := grokSummaryUsage(&summary)
		if usage != nil && (usage.hasAnyTokens() || usage.costUSD() != nil) {
			ts := defaultTime
			if ts.IsZero() {
				ts = time.Now().UTC()
			}
			ev := grokUsageEvent(sessionID, cwd, firstNonEmptyGrok(usage.modelID(), defaultModel), "summary", ts, usage, machine)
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

func grokUsageEvents(usage grokUsageFile, sessionID, cwd, defaultModel string, defaultTime time.Time, machine backfillMachine) []AICodeBackfillEvent {
	var events []AICodeBackfillEvent
	for i, turn := range usage.Turns {
		body := turn.grokUsageBody
		if !body.hasAnyTokens() && body.costUSD() == nil {
			continue
		}
		ts := parseGrokTime(turn.EndedAt)
		if ts.IsZero() {
			ts = defaultTime
		}
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		n := turn.TurnNumber
		if n == 0 {
			n = i + 1
		}
		events = append(events, grokUsageEvent(sessionID, cwd, firstNonEmptyGrok(body.modelID(), defaultModel), fmt.Sprintf("turn:%d", n), ts, &body, machine))
	}
	if len(events) > 0 {
		return events
	}
	if usage.Session.hasAnyTokens() || usage.Session.costUSD() != nil {
		ts := parseGrokTime(usage.UpdatedAt)
		if ts.IsZero() {
			ts = defaultTime
		}
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		events = append(events, grokUsageEvent(sessionID, cwd, firstNonEmptyGrok(usage.Session.modelID(), defaultModel), "session", ts, &usage.Session, machine))
	}
	return events
}

func grokUsageEvent(sessionID, cwd, model, suffix string, ts time.Time, usage *grokUsageBody, machine backfillMachine) AICodeBackfillEvent {
	ev := newBackfillEvent(AICodeClientCursor, AICodeEventApiRequest, grokBackfillEventID(sessionID, suffix), sessionID, ts)
	machine.apply(&ev)
	ev.Pwd = cwd
	ev.Model = model
	ev.InputTokens = UncachedInputTokens(usage.input(), usage.cacheRead(), usage.cacheCreation())
	ev.OutputTokens = usage.output()
	ev.ReasoningTokens = usage.reasoning()
	ev.CacheReadTokens = usage.cacheRead()
	ev.CacheCreationTokens = usage.cacheCreation()
	ev.CostUSD = usage.costUSD()
	return ev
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
	if base.CacheReadTokens == nil && base.CacheReadSnake == nil && base.CachedReadTokens == nil {
		base.CacheReadTokens = s.CacheReadTokens
	}
	if base.CostUsd == nil && base.CostUsdSnake == nil && base.CostUsdTicks == nil {
		base.CostUsd = s.CostUsd
		base.CostUsdSnake = s.CostUsdSnake
		base.CostUsdTicks = s.CostUsdTicks
	}
	return &base
}

func parseGrokUpdates(f *os.File, sessionID, cwd, defaultModel string, defaultTime time.Time, machine backfillMachine, opts BackfillOptions) ([]AICodeBackfillEvent, int) {
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var events []AICodeBackfillEvent
	badLines := 0
	var pending strings.Builder
	var pendingMarker string
	var pendingTS time.Time
	var pendingModel string
	promptIndex := 0

	flush := func() {
		prompt := UnwrapGrokPrompt(pending.String())
		pending.Reset()
		if prompt == "" {
			return
		}
		promptIndex++
		ts := pendingTS
		if ts.IsZero() {
			ts = defaultTime
		}
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		ev := newBackfillEvent(AICodeClientCursor, AICodeEventUserPrompt, grokBackfillEventID(sessionID, fmt.Sprintf("p:%d", promptIndex)), sessionID, ts)
		machine.apply(&ev)
		ev.Pwd = cwd
		ev.Model = firstNonEmptyGrok(pendingModel, defaultModel)
		promptLen := len(prompt)
		ev.PromptLength = &promptLen
		if !opts.NoPrompts {
			ev.Prompt = CapAICodeText(prompt, AICodeOtelMaxTextBytes)
		}
		events = append(events, ev)
		pendingMarker = ""
		pendingModel = ""
		pendingTS = time.Time{}
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			badLines++
			continue
		}
		if text, marker, model, ts, ok := grokUserChunk(raw); ok {
			if pending.Len() > 0 && marker != "" && pendingMarker != "" && marker != pendingMarker {
				flush()
			}
			pending.WriteString(text)
			if marker != "" {
				pendingMarker = marker
			}
			if model != "" {
				pendingModel = model
			}
			if !ts.IsZero() {
				pendingTS = ts
			}
			continue
		}
		flush()
		if ev := parseGrokLegacyPrompt(raw, sessionID, cwd, defaultModel, defaultTime, promptIndex+1, machine, opts); ev != nil {
			promptIndex++
			events = append(events, *ev)
		}
	}
	flush()
	return events, badLines
}

func grokUserChunk(raw map[string]any) (text, marker, model string, ts time.Time, ok bool) {
	params, _ := raw["params"].(map[string]any)
	update, _ := params["update"].(map[string]any)
	if update == nil {
		update, _ = raw["update"].(map[string]any)
	}
	if update == nil {
		return "", "", "", time.Time{}, false
	}
	kind := strings.ToLower(grokString(update["sessionUpdate"]))
	if kind != "user_message_chunk" && kind != "user_message" {
		return "", "", "", time.Time{}, false
	}
	text = grokContentText(update["content"])
	if text == "" {
		text = firstNonEmptyGrok(grokString(update["text"]), grokString(update["prompt"]))
	}
	marker = grokPromptMarker(params, update)
	model = grokChunkModel(update, params)
	ts = firstGrokTime(raw["timestamp"], grokMetaTime(params), grokMetaTime(update))
	return text, marker, model, ts, true
}

func grokPromptMarker(params, update map[string]any) string {
	if meta, _ := params["_meta"].(map[string]any); meta != nil {
		if id := firstNonEmptyGrok(grokString(meta["promptId"]), grokAnyString(meta["promptIndex"])); id != "" {
			return id
		}
	}
	if meta, _ := update["_meta"].(map[string]any); meta != nil {
		return firstNonEmptyGrok(grokString(meta["promptId"]), grokAnyString(meta["promptIndex"]))
	}
	return ""
}

func grokChunkModel(update, params map[string]any) string {
	if meta, _ := update["_meta"].(map[string]any); meta != nil {
		if model := grokString(meta["modelId"]); model != "" {
			return model
		}
	}
	if meta, _ := params["_meta"].(map[string]any); meta != nil {
		return grokString(meta["modelId"])
	}
	return ""
}

func grokMetaTime(obj map[string]any) any {
	if obj == nil {
		return nil
	}
	meta, _ := obj["_meta"].(map[string]any)
	if meta == nil {
		return nil
	}
	return meta["agentTimestampMs"]
}

func grokContentText(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case map[string]any:
		if text, _ := c["text"].(string); text != "" {
			return text
		}
		return grokContentText(c["content"])
	case []any:
		var parts []string
		for _, item := range c {
			if text := grokContentText(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func parseGrokLegacyUsage(f *os.File, sessionID, cwd, defaultModel string, defaultTime time.Time, machine backfillMachine) ([]AICodeBackfillEvent, int) {
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var events []AICodeBackfillEvent
	badLines := 0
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
		if _, _, _, _, ok := grokUserChunk(raw); ok {
			continue
		}
		usage := extractGrokUsageFromMap(raw)
		if usage == nil || (!usage.hasAnyTokens() && usage.costUSD() == nil) {
			continue
		}
		ts := firstGrokTime(raw["timestamp"], raw["createdAt"], raw["created_at"], raw["time"], raw["ts"])
		if ts.IsZero() {
			ts = defaultTime
		}
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		events = append(events, grokUsageEvent(
			sessionID,
			firstNonEmptyGrok(grokString(raw["cwd"]), cwd),
			firstNonEmptyGrok(grokString(raw["model"]), usage.modelID(), defaultModel),
			fmt.Sprintf("u:%d", lineNo),
			ts,
			usage,
			machine,
		))
	}
	return events, badLines
}

func parseGrokLegacyPrompt(raw map[string]any, sessionID, cwd, defaultModel string, defaultTime time.Time, lineNo int, machine backfillMachine, opts BackfillOptions) *AICodeBackfillEvent {
	kind := strings.ToLower(firstNonEmptyGrok(grokString(raw["type"]), grokString(raw["kind"]), grokString(raw["event"]), grokString(raw["role"])))
	if kind != "user" && kind != "user_prompt" && kind != "prompt" {
		return nil
	}
	prompt := UnwrapGrokPrompt(firstNonEmptyGrok(grokString(raw["prompt"]), grokContentText(raw["content"]), grokString(raw["text"])))
	if prompt == "" {
		return nil
	}
	ts := firstGrokTime(raw["timestamp"], raw["createdAt"], raw["created_at"], raw["time"], raw["ts"])
	if ts.IsZero() {
		ts = defaultTime
	}
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	ev := newBackfillEvent(AICodeClientCursor, AICodeEventUserPrompt, grokBackfillEventID(sessionID, fmt.Sprintf("legacy:%d", lineNo)), sessionID, ts)
	machine.apply(&ev)
	ev.Pwd = firstNonEmptyGrok(grokString(raw["cwd"]), cwd)
	ev.Model = firstNonEmptyGrok(grokString(raw["model"]), defaultModel)
	promptLen := len(prompt)
	ev.PromptLength = &promptLen
	if !opts.NoPrompts {
		ev.Prompt = CapAICodeText(prompt, AICodeOtelMaxTextBytes)
	}
	return &ev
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

// UnwrapGrokPrompt takes off the <user_query> element Grok Build wraps what the user typed in.
// The server reads a prompt that is nothing but an XML element as one the agent's harness wrote
// and never counts or shows it as a prompt. Anything after the element isn't the user's, and a
// capped prompt may have lost its closing tag.
func UnwrapGrokPrompt(prompt string) string {
	inner, ok := strings.CutPrefix(strings.TrimSpace(prompt), "<user_query>")
	if !ok {
		return prompt
	}
	if end := strings.LastIndex(inner, "</user_query>"); end >= 0 {
		inner = inner[:end]
	}
	return strings.TrimSpace(inner)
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

func grokAnyString(v any) string {
	switch n := v.(type) {
	case string:
		return strings.TrimSpace(n)
	case float64:
		return strconv.FormatInt(int64(n), 10)
	case json.Number:
		return n.String()
	}
	return ""
}

func grokModelString(v any) string {
	switch m := v.(type) {
	case string:
		return strings.TrimSpace(m)
	case map[string]any:
		return firstNonEmptyGrok(grokString(m["id"]), grokString(m["modelId"]), grokString(m["model_id"]))
	}
	return ""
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
	case json.Number:
		if n, err := t.Int64(); err == nil && n > 0 {
			return grokUnixToTime(n)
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
