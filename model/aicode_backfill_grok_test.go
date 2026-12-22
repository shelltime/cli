package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseGrokSessions_UpdatesAndSummary(t *testing.T) {
	root := t.TempDir()

	// Session 1: updates.jsonl with per-turn usage + user prompt + .cwd file
	group1 := filepath.Join(root, "my-repo-slug")
	sess1Dir := filepath.Join(group1, "grok-sess-1")
	require.NoError(t, os.MkdirAll(sess1Dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(group1, ".cwd"), []byte("/Users/dev/project-a\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sess1Dir, "summary.json"), []byte(`{
		"id": "grok-sess-1",
		"model": "grok-4.7",
		"createdAt": "2026-12-01T10:00:00Z",
		"updatedAt": "2026-12-01T10:05:00Z"
	}`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sess1Dir, "updates.jsonl"), []byte(
		`{"type":"user_prompt","timestamp":"2026-12-01T10:00:01Z","prompt":"fix the parser"}`+"\n"+
			`{"type":"turn_completed","timestamp":"2026-12-01T10:01:00Z","model":"grok-4.7","usage":{"inputTokens":1200,"outputTokens":300,"reasoningTokens":150,"cacheReadTokens":400,"costUsdTicks":250000000}}`+"\n",
	), 0644))

	// Session 2: summary.json aggregate usage only, URL-encoded slug cwd
	group2 := filepath.Join(root, "%2FUsers%2Fdev%2Fproject-b")
	sess2Dir := filepath.Join(group2, "grok-sess-2")
	require.NoError(t, os.MkdirAll(sess2Dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sess2Dir, "summary.json"), []byte(`{
		"sessionId": "grok-sess-2",
		"model": "grok-4.7-fast",
		"createdAt": "2026-12-02T12:00:00Z",
		"usage": {
			"input_tokens": 500,
			"output_tokens": 100,
			"costUsdTicks": 100000000
		}
	}`), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 2)

	s1 := res.Sessions[0]
	assert.Equal(t, "grok-sess-1", s1.ID)
	assert.Equal(t, AICodeClientCursor, s1.ClientType)
	require.Len(t, s1.Events, 2)
	assert.Equal(t, "/Users/dev/project-a", s1.Events[0].Pwd)
	assert.Equal(t, AICodeEventUserPrompt, s1.Events[0].EventType)
	assert.Equal(t, "fix the parser", s1.Events[0].Prompt)
	assert.Equal(t, AICodeEventApiRequest, s1.Events[1].EventType)
	assert.Equal(t, "grok-4.7", s1.Events[1].Model)
	require.NotNil(t, s1.Events[1].InputTokens)
	assert.Equal(t, 1200, *s1.Events[1].InputTokens)
	require.NotNil(t, s1.Events[1].ReasoningTokens)
	assert.Equal(t, 150, *s1.Events[1].ReasoningTokens)
	require.NotNil(t, s1.Events[1].CostUSD)
	assert.InDelta(t, 0.025, *s1.Events[1].CostUSD, 1e-9)

	s2 := res.Sessions[1]
	assert.Equal(t, "grok-sess-2", s2.ID)
	require.Len(t, s2.Events, 1)
	assert.Equal(t, "/Users/dev/project-b", s2.Events[0].Pwd)
	assert.Equal(t, AICodeEventApiRequest, s2.Events[0].EventType)
	require.NotNil(t, s2.Events[0].CostUSD)
	assert.InDelta(t, 0.01, *s2.Events[0].CostUSD, 1e-9)
}

func TestParseGrokSessions_RespectsNoPrompts(t *testing.T) {
	root := t.TempDir()
	sessDir := filepath.Join(root, "repo", "s1")
	require.NoError(t, os.MkdirAll(sessDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sessDir, "updates.jsonl"), []byte(
		`{"type":"user_prompt","timestamp":"2026-12-01T10:00:01Z","prompt":"secret prompt"}`+"\n",
	), 0644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{NoPrompts: true})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	require.Len(t, res.Sessions[0].Events, 1)
	assert.Empty(t, res.Sessions[0].Events[0].Prompt)
	require.NotNil(t, res.Sessions[0].Events[0].PromptLength)
	assert.Equal(t, len("secret prompt"), *res.Sessions[0].Events[0].PromptLength)
}
