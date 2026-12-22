package model

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeGrokUnifiedSession lays out a session the way Grok Build 2.0.25 does.
func writeGrokUnifiedSession(t *testing.T, home, id, usage string) {
	t.Helper()
	dir := filepath.Join(home, "agent-host", "sessions", id)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	meta := `{"schemaVersion":1,"sessionId":"` + id + `","createdAtMs":1797927238691,"workspacePaths":["/work/app"]}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644))
	if usage != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "usage.json"), []byte(usage), 0o644))
	}
}

const grokUnifiedUsage = `{"sessionId":"s1","updatedAt":"2026-12-22T08:13:59.5Z","session":{"inputTokens":20000,"outputTokens":1400,"cachedReadTokens":16000,"primaryModelId":"grok-4.6"},
"turns":[{"turnNumber":1,"endedAt":"2026-12-22T08:13:59.5Z","inputTokens":20000,"outputTokens":1400,"cachedReadTokens":16000,"cacheCreationTokens":0,"primaryModelId":"grok-4.6"}]}`

func TestParseGrokUnifiedSessions(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "sessions")
	writeGrokUnifiedSession(t, home, "s1", grokUnifiedUsage)
	writeGrokUnifiedSession(t, home, "s2", "")
	writeGrokUnifiedSession(t, home, "empty", "")
	group := filepath.Join(root, "%2Fwork%2Fapp")
	require.NoError(t, os.MkdirAll(group, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(group, "prompt_history.jsonl"), []byte(
		`{"timestamp":"2026-12-22T08:13:58.8Z","session_id":"s1","prompt":"fix the build","is_bash":false}
{"timestamp":"2026-12-22T08:13:59Z","session_id":"s1","prompt":"ls","is_bash":true}
not json
{"timestamp":"2026-12-22T08:14:42Z","session_id":"s2","prompt":"no usage yet","is_bash":false}
`), 0o644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	assert.Equal(t, 1, res.BadLines)
	require.Len(t, res.Sessions, 2)

	s1 := res.Sessions[0]
	assert.Equal(t, "s1", s1.ID)
	require.Len(t, s1.Events, 2)
	prompt, usage := s1.Events[0], s1.Events[1]
	assert.Equal(t, AICodeEventUserPrompt, prompt.EventType)
	assert.Equal(t, "fix the build", prompt.Prompt)
	assert.Equal(t, "/work/app", prompt.Pwd)
	assert.Equal(t, AICodeEventApiRequest, usage.EventType)
	assert.Equal(t, 4000, *usage.InputTokens)
	assert.Equal(t, 16000, *usage.CacheReadTokens)
	assert.Equal(t, "grok-4.6", usage.Model)
	assert.Equal(t, "/work/app", usage.Pwd)
	assert.True(t, s1.End.Equal(time.Date(2026, 12, 22, 8, 13, 59, 0, time.UTC)))

	assert.Equal(t, "s2", res.Sessions[1].ID)
	assert.Equal(t, "no usage yet", res.Sessions[1].Events[0].Prompt)

	private, err := ParseGrokSessions([]string{root}, BackfillOptions{NoPrompts: true})
	require.NoError(t, err)
	assert.Empty(t, private.Sessions[0].Events[0].Prompt)
	assert.Equal(t, len("fix the build"), *private.Sessions[0].Events[0].PromptLength)
}

func TestParseGrokUnifiedSessionsOneID(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "sessions")
	// usage.json names the session s1, meta.json and the prompt history "other"
	writeGrokUnifiedSession(t, home, "other", grokUnifiedUsage)
	group := filepath.Join(root, "%2Fwork%2Fapp")
	require.NoError(t, os.MkdirAll(group, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(group, "prompt_history.jsonl"), []byte(
		`{"timestamp":"2026-12-22T08:13:58.8Z","session_id":"other","prompt":"fix the build","is_bash":false}`), 0o644))

	res, err := ParseGrokSessions([]string{root}, BackfillOptions{})
	require.NoError(t, err)
	require.Len(t, res.Sessions, 1)
	assert.Equal(t, "s1", res.Sessions[0].ID)
	require.Len(t, res.Sessions[0].Events, 2)
	for _, ev := range res.Sessions[0].Events {
		assert.Equal(t, "s1", ev.SessionID)
	}
}

func TestGrokUnifiedMetaCwd(t *testing.T) {
	assert.Empty(t, grokUnifiedMeta{}.cwd())
	assert.Equal(t, "/work/app", grokUnifiedMeta{WorkspacePaths: []string{"", "/work/app"}}.cwd())
}

func TestGrokSessionCwdUnified(t *testing.T) {
	home := t.TempDir()
	writeGrokUnifiedSession(t, home, "s1", "")
	// 2.x may not have written sessions/ yet
	assert.Equal(t, "/work/app", GrokSessionCwd([]string{filepath.Join(home, "sessions")}, "s1"))
	assert.Empty(t, GrokSessionCwd([]string{filepath.Join(home, "sessions")}, "s2"))
}
