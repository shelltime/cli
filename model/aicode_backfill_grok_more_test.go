package model

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseGrokSessions_SessionFolderSummaryUsageAndChunks(t *testing.T) {
	root := t.TempDir()
	// A session directory directly under the root, not grouped by cwd.
	sessDir := filepath.Join(root, "direct-sess")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "not-a-dir"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "summary.json"), []byte(`{
		"session_id": "direct-sess",
		"workspace_root": "/Users/dev/direct",
		"currentModelId": {"model_id": "grok-4.7"},
		"createdAt": 1764583201,
		"usage": {"input_tokens": 11, "output_tokens": 3, "reasoning_tokens": 1, "cache_read_tokens": 4, "cache_creation_tokens": 2, "cost_usd": 0.004, "model": "grok-4.7"}
	}`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "updates.jsonl"), []byte(
		`{"timestamp":"2026-12-01T10:00:00Z","update":{"sessionUpdate":"user_message","text":"hello","_meta":{"promptIndex":1,"modelId":"grok-4.7"}}}`+"\n"+
			`{"params":{"update":{"sessionUpdate":"user_message_chunk","content":[{"text":"second"},{"content":" prompt"}],"_meta":{"promptId":"p2"}}}}`+"\n"+
			`{"params":{"update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"third"},"prompt":""},"_meta":{"promptId":"p3","agentTimestampMs":1764583260000}}}`+"\n",
	), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	s := res.Sessions[0]
	assert.Equal(t, "direct-sess", s.ID)
	require.GreaterOrEqual(t, len(s.Events), 4)

	var prompts []string
	var usage *AICodeBackfillEvent
	for i := range s.Events {
		ev := s.Events[i]
		if ev.EventType == AICodeEventUserPrompt {
			prompts = append(prompts, ev.Prompt)
		}
		if ev.EventType == AICodeEventApiRequest {
			usage = &s.Events[i]
		}
	}
	assert.ElementsMatch(t, []string{"hello", "second\n prompt", "third"}, prompts)
	require.NotNil(t, usage)
	require.NotNil(t, usage.InputTokens)
	// 11 less 4 cache reads and 2 cache writes
	assert.Equal(t, 5, *usage.InputTokens)
	require.NotNil(t, usage.CostUSD)
	assert.InDelta(t, 0.004, *usage.CostUSD, 1e-9)
	assert.Equal(t, "/Users/dev/direct", usage.Pwd)
}

func TestParseGrokSessions_TurnWithoutNumberAndEmptyTurns(t *testing.T) {
	root := t.TempDir()
	sessDir := filepath.Join(root, "group", "sess")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "usage.json"), []byte(`{
		"sessionId": "from-usage",
		"updatedAt": "not-a-time",
		"session": {"inputTokens": 9, "outputTokens": 1, "costUsd": 0.01, "primaryModelId": "grok-4.7"},
		"turns": [
			{"endedAt": "", "outputTokens": 0},
			{"inputTokens": 9, "outputTokens": 1, "cacheReadTokens": 2, "costUsdTicks": 100000000}
		]
	}`), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	assert.Equal(t, "from-usage", res.Sessions[0].ID)
	require.Len(t, res.Sessions[0].Events, 1)
	ev := res.Sessions[0].Events[0]
	require.NotNil(t, ev.CacheReadTokens)
	assert.Equal(t, 2, *ev.CacheReadTokens)
	require.NotNil(t, ev.CostUSD)
	assert.InDelta(t, 0.01, *ev.CostUSD, 1e-9)
}

func TestParseGrokSessions_SessionTotalsWhenTurnsEmpty(t *testing.T) {
	root := t.TempDir()
	sessDir := filepath.Join(root, "group", "sess")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "summary.json"), []byte(`{"id":"sess","cwd":"/tmp/x"}`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "usage.json"), []byte(`{
		"updatedAt": "2026-12-04T00:00:00Z",
		"session": {"inputTokens": 5, "outputTokens": 2, "costUsd": 0.002},
		"turns": []
	}`), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	require.Len(t, res.Sessions[0].Events, 1)
	assert.Equal(t, AICodeEventApiRequest, res.Sessions[0].Events[0].EventType)
}

func TestParseGrokSessions_BadSummaryAndEmptySession(t *testing.T) {
	root := t.TempDir()
	bad := filepath.Join(root, "group", "bad")
	empty := filepath.Join(root, "group", "empty")
	require.NoError(t, os.MkdirAll(bad, 0755))
	require.NoError(t, os.MkdirAll(empty, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(bad, "summary.json"), []byte(`{`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(empty, "usage.json"), []byte(`{"session":{},"turns":[]}`), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	assert.Empty(t, res.Sessions)
	assert.GreaterOrEqual(t, res.BadLines, 1)
	assert.GreaterOrEqual(t, res.Files, 2)
}

func TestParseGrokSessions_LegacyKindsAndFlatUsage(t *testing.T) {
	root := t.TempDir()
	sessDir := filepath.Join(root, "slug-only", "legacy")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "updates.jsonl"), []byte(
		"\n"+
			`{"role":"user","text":"from role","cwd":"/tmp/role","model":"grok-4.7","ts":1764583201}`+"\n"+
			`{"kind":"prompt","content":"from content"}`+"\n"+
			`{"event":"user","prompt":""}`+"\n"+
			`{"type":"other","inputTokens":3,"outputTokens":1,"costUsd":0.001,"model":"grok-4.7"}`+"\n",
	), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	require.Len(t, res.Sessions[0].Events, 3)
	assert.Equal(t, "from role", res.Sessions[0].Events[0].Prompt)
	assert.Equal(t, "/tmp/role", res.Sessions[0].Events[0].Pwd)
	assert.Equal(t, "from content", res.Sessions[0].Events[1].Prompt)
	assert.Equal(t, AICodeEventApiRequest, res.Sessions[0].Events[2].EventType)
}

func TestGrokUsageHelpersAndTimeParsing(t *testing.T) {
	assert.Nil(t, (*grokUsageBody)(nil).input())
	assert.Nil(t, (*grokUsageBody)(nil).output())
	assert.Nil(t, (*grokUsageBody)(nil).reasoning())
	assert.Nil(t, (*grokUsageBody)(nil).cacheRead())
	assert.Nil(t, (*grokUsageBody)(nil).cacheCreation())
	assert.Nil(t, (*grokUsageBody)(nil).costUSD())
	assert.Empty(t, (*grokUsageBody)(nil).modelID())
	assert.False(t, (*grokUsageBody)(nil).hasAnyTokens())
	assert.Nil(t, grokSummaryUsage(nil))

	in, out, reason, cache, created := 1, 2, 3, 4, 5
	cost := 0.5
	body := grokUsageBody{
		InputSnake: &in, OutputSnake: &out, ReasoningSnake: &reason,
		CacheReadSnake: &cache, CacheCreationSnake: &created, CostUsd: &cost,
	}
	assert.Equal(t, 1, *body.input())
	assert.Equal(t, 2, *body.output())
	assert.Equal(t, 3, *body.reasoning())
	assert.Equal(t, 4, *body.cacheRead())
	assert.Equal(t, 5, *body.cacheCreation())
	assert.InDelta(t, 0.5, *body.costUSD(), 1e-9)
	assert.True(t, body.hasAnyTokens())

	assert.Equal(t, "7", grokAnyString(json.Number("7")))
	assert.Empty(t, grokAnyString(true))
	assert.Equal(t, "grok-4", grokModelString(" grok-4 "))
	assert.Empty(t, grokModelString(3))
	assert.True(t, parseGrokTime(int64(1764583201)).Equal(time.Unix(1764583201, 0).UTC()))
	assert.True(t, parseGrokTime(json.Number("1764583201000")).Equal(time.UnixMilli(1764583201000).UTC()))
	assert.True(t, parseGrokTime("").IsZero())
	assert.True(t, parseGrokTime("nope").IsZero())
	assert.True(t, parseGrokTime(float64(0)).IsZero())
	assert.True(t, firstGrokTime("nope", "2026-12-01T00:00:00Z").Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)))
	assert.Equal(t, "kept", grokContentText(map[string]any{"content": "kept"}))
	assert.Empty(t, grokContentText(12))

	home := t.TempDir()
	t.Setenv("GROK_HOME", " "+home+" ")
	assert.Equal(t, []string{filepath.Join(home, "sessions")}, GrokSessionRoots(), "the folder config.toml is read from")
	t.Setenv("GROK_HOME", "")
	t.Setenv("HOME", home)
	assert.Equal(t, []string{filepath.Join(home, ".grok", "sessions")}, GrokSessionRoots())
}

func TestGrokWithoutAHomeFolderLeavesTheCurrentFolderAlone(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GROK_HOME", "")
	t.Setenv("HOME", "")

	assert.Empty(t, ResolveGrokHome())
	assert.Empty(t, GrokSessionRoots())

	svc := NewGrokOtelConfigService()
	ok, err := svc.Check()
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, svc.Uninstall())
	require.ErrorContains(t, svc.Install(), "no home folder")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}
