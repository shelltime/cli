package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseGrokSessions_OfficialUsageAndACPUpdates(t *testing.T) {
	root := t.TempDir()

	group1 := filepath.Join(root, "my-repo-slug")
	sess1Dir := filepath.Join(group1, "grok-sess-1")
	require.NoError(t, os.MkdirAll(sess1Dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(group1, ".cwd"), []byte("/Users/dev/project-a\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sess1Dir, "summary.json"), []byte(`{
		"info": {"id": "grok-sess-1", "cwd": "/Users/dev/project-a"},
		"current_model_id": "grok-4.7",
		"created_at": "2026-12-01T10:00:00Z",
		"updated_at": "2026-12-01T10:05:00Z",
		"generated_title": "Fix the parser"
	}`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sess1Dir, "updates.jsonl"), []byte(
		`{"timestamp":1764583201,"method":"session/update","params":{"sessionId":"grok-sess-1","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"fix "}},"_meta":{"promptId":"p1","agentTimestampMs":1764583201000}}}`+"\n"+
			`{"timestamp":1764583201,"method":"session/update","params":{"sessionId":"grok-sess-1","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"the parser"},"_meta":{"modelId":"grok-4.7"}},"_meta":{"promptId":"p1"}}}`+"\n"+
			`{"timestamp":1764583260,"method":"session/update","params":{"sessionId":"grok-sess-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done"}}}}`+"\n",
	), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sess1Dir, "usage.json"), []byte(`{
		"sessionId": "grok-sess-1",
		"updatedAt": "2026-12-01T10:01:00Z",
		"session": {"inputTokens": 1200, "outputTokens": 300, "reasoningTokens": 150, "cachedReadTokens": 400, "costUsdTicks": 250000000, "primaryModelId": "grok-4.7"},
		"turns": [{
			"turnNumber": 1,
			"endedAt": "2026-12-01T10:01:00Z",
			"inputTokens": 1200,
			"outputTokens": 300,
			"reasoningTokens": 150,
			"cachedReadTokens": 400,
			"cacheCreationTokens": 20,
			"costUsdTicks": 250000000,
			"primaryModelId": "grok-4.7"
		}]
	}`), 0644))

	group2 := filepath.Join(root, "%2FUsers%2Fdev%2Fproject-b")
	sess2Dir := filepath.Join(group2, "grok-sess-2")
	require.NoError(t, os.MkdirAll(sess2Dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sess2Dir, "summary.json"), []byte(`{
		"info": {"id": "grok-sess-2", "cwd": "/Users/dev/project-b"},
		"current_model_id": "grok-4.7-fast",
		"created_at": "2026-12-02T12:00:00Z"
	}`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sess2Dir, "usage.json"), []byte(`{
		"sessionId": "grok-sess-2",
		"updatedAt": "2026-12-02T12:05:00Z",
		"session": {"input_tokens": 500, "output_tokens": 100, "costUsdTicks": 100000000},
		"turns": []
	}`), 0644))

	res, err := ParseGrokSessions([]string{root, filepath.Join(root, "missing")}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 2)

	s1 := res.Sessions[0]
	assert.Equal(t, "grok-sess-1", s1.ID)
	assert.Equal(t, AICodeClientCursor, s1.ClientType)
	require.Len(t, s1.Events, 2)
	assert.Equal(t, "/Users/dev/project-a", s1.Events[0].Pwd)
	assert.Equal(t, AICodeEventUserPrompt, s1.Events[0].EventType)
	assert.Equal(t, "fix the parser", s1.Events[0].Prompt)
	assert.Equal(t, "grok-4.7", s1.Events[0].Model)
	assert.Equal(t, AICodeEventApiRequest, s1.Events[1].EventType)
	assert.Equal(t, "grok-4.7", s1.Events[1].Model)
	require.NotNil(t, s1.Events[1].InputTokens)
	// 1200 less 400 cache reads and 20 cache writes
	assert.Equal(t, 780, *s1.Events[1].InputTokens)
	require.NotNil(t, s1.Events[1].CacheReadTokens)
	assert.Equal(t, 400, *s1.Events[1].CacheReadTokens)
	require.NotNil(t, s1.Events[1].CacheCreationTokens)
	assert.Equal(t, 20, *s1.Events[1].CacheCreationTokens)
	require.NotNil(t, s1.Events[1].ReasoningTokens)
	assert.Equal(t, 150, *s1.Events[1].ReasoningTokens)
	require.NotNil(t, s1.Events[1].CostUSD)
	assert.InDelta(t, 0.025, *s1.Events[1].CostUSD, 1e-9)

	s2 := res.Sessions[1]
	assert.Equal(t, "grok-sess-2", s2.ID)
	require.Len(t, s2.Events, 1)
	assert.Equal(t, "/Users/dev/project-b", s2.Events[0].Pwd)
	assert.Equal(t, AICodeEventApiRequest, s2.Events[0].EventType)
	assert.Equal(t, "grok-4.7-fast", s2.Events[0].Model)
	require.NotNil(t, s2.Events[0].CostUSD)
	assert.InDelta(t, 0.01, *s2.Events[0].CostUSD, 1e-9)
}

func TestParseGrokSessions_RespectsNoPrompts(t *testing.T) {
	root := t.TempDir()
	sessDir := filepath.Join(root, "repo", "s1")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "updates.jsonl"), []byte(
		`{"timestamp":1764583201,"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"secret prompt"}},"_meta":{"promptId":"p1"}}}`+"\n",
	), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{NoPrompts: true})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	require.Len(t, res.Sessions[0].Events, 1)
	assert.Empty(t, res.Sessions[0].Events[0].Prompt)
	require.NotNil(t, res.Sessions[0].Events[0].PromptLength)
	assert.Equal(t, len("secret prompt"), *res.Sessions[0].Events[0].PromptLength)
}

func TestParseGrokSessions_UnwrapsUserQuery(t *testing.T) {
	root := t.TempDir()
	sessDir := filepath.Join(root, "repo", "s1")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "updates.jsonl"), []byte(
		`{"timestamp":1764583201,"method":"session/update","params":{"sessionId":"s1","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"<user_query>\nfix the build\n</user_query>"}},"_meta":{"promptId":"p1"}}}`+"\n",
	), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	require.Len(t, res.Sessions[0].Events, 1)
	assert.Equal(t, "fix the build", res.Sessions[0].Events[0].Prompt)
	require.NotNil(t, res.Sessions[0].Events[0].PromptLength)
	assert.Equal(t, len("fix the build"), *res.Sessions[0].Events[0].PromptLength)
}

func TestParseGrokSessions_LegacyFlatLinesAndBadJSON(t *testing.T) {
	root := t.TempDir()
	sessDir := filepath.Join(root, "%2Ftmp%2Flegacy", "legacy-1")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "summary.json"), []byte(`{"id":"legacy-1","model":"grok-4.7","createdAt":"2026-12-03T00:00:00Z"}`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "updates.jsonl"), []byte(
		"not-json\n"+
			`{"type":"user_prompt","timestamp":"2026-12-03T00:00:01Z","prompt":"legacy prompt"}`+"\n"+
			`{"type":"turn_completed","timestamp":"2026-12-03T00:01:00Z","model":"grok-4.7","usage":{"inputTokens":10,"outputTokens":4,"cacheReadTokens":2,"costUsd":0.002}}`+"\n",
	), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "usage.json"), []byte(`{`), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	assert.GreaterOrEqual(t, res.BadLines, 2)
	require.Len(t, res.Sessions[0].Events, 2)
	assert.Equal(t, "legacy prompt", res.Sessions[0].Events[0].Prompt)
	assert.Equal(t, "/tmp/legacy", res.Sessions[0].Events[0].Pwd)
	require.NotNil(t, res.Sessions[0].Events[1].CostUSD)
	assert.InDelta(t, 0.002, *res.Sessions[0].Events[1].CostUSD, 1e-9)
}

func TestGrokSessionRootsAndHelpers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GROK_HOME", home)
	roots := GrokSessionRoots()
	require.Equal(t, []string{filepath.Join(home, "sessions")}, roots)

	assert.Equal(t, "42", grokAnyString(float64(42)))
	assert.Equal(t, "grok-4", grokModelString(map[string]any{"id": "grok-4"}))
	assert.True(t, parseGrokTime("1764583201000").Equal(parseGrokTime(float64(1764583201000))))
	assert.Equal(t, "hello", grokContentText([]any{map[string]any{"text": "hello"}}))
}
