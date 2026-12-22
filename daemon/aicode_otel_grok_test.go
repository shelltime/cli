package daemon

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/malamtime/cli/model"
)

func grokResource(serviceName string) *otelResource {
	return &otelResource{
		source: model.AICodeOtelSourceGrokBuild,
		attrs:  &model.AICodeOtelResourceAttributes{ServiceName: serviceName},
	}
}

func TestUnwrapGrokPrompt(t *testing.T) {
	tests := map[string]string{
		"<user_query>\nfix the build\n</user_query>": "fix the build",
		// Capped before the closing tag
		"<user_query>\nfix the bui": "fix the bui",
		"<user_query>\nfix it\n</user_query>\n<attached_files>\na.go\n</attached_files>": "fix it",
		"<user_query>\nwhat is </user_query> for?\n</user_query>":                        "what is </user_query> for?",
		"fix the build": "fix the build",
		"why does <user_query> show up in my logs?": "why does <user_query> show up in my logs?",
		"<system-reminder>\nx\n</system-reminder>":  "<system-reminder>\nx\n</system-reminder>",
		"": "",
	}
	for prompt, want := range tests {
		assert.Equal(t, want, model.UnwrapGrokPrompt(prompt))
	}
}

func TestNormalizeGrokEvent(t *testing.T) {
	repoDir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:acme/widgets.git"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		require.NoError(t, cmd.Run())
	}
	grokHome := t.TempDir()
	t.Setenv("GROK_HOME", grokHome)
	groupDir := filepath.Join(grokHome, "sessions", url.PathEscape(repoDir))
	require.NoError(t, os.MkdirAll(filepath.Join(groupDir, "s1"), 0o755))

	p := NewAICodeOtelProcessor(model.ShellTimeConfig{})

	event := &model.AICodeOtelEvent{
		SessionID:       "s1",
		Prompt:          "<user_query>\nhi\n</user_query>",
		PromptLength:    new(29),
		InputTokens:     new(10000),
		CacheReadTokens: new(8000),
		OutputTokens:    new(700),
	}
	p.normalizeGrokEvent(t.Context(), event, grokResource(grokServiceName))
	assert.Equal(t, "hi", event.Prompt)
	assert.Equal(t, 2, *event.PromptLength)
	assert.Equal(t, 2000, *event.InputTokens)
	assert.Equal(t, 8000, *event.CacheReadTokens)
	assert.Equal(t, 700, *event.OutputTokens)
	assert.Equal(t, repoDir, event.Pwd)
	assert.Equal(t, "https://github.com/acme/widgets", event.Attributes[model.AICodeRepositoryAttribute])

	// A session that isn't on disk yet is found once it is
	late := &model.AICodeOtelEvent{SessionID: "s2"}
	p.normalizeGrokEvent(t.Context(), late, grokResource(grokServiceName))
	assert.Empty(t, late.Pwd)
	require.NoError(t, os.MkdirAll(filepath.Join(groupDir, "s2"), 0o755))
	p.normalizeGrokEvent(t.Context(), late, grokResource(grokServiceName))
	assert.Equal(t, repoDir, late.Pwd)

	// Another product's record keeps its own counts
	other := &model.AICodeOtelEvent{SessionID: "s1", InputTokens: new(10), CacheReadTokens: new(4)}
	p.normalizeGrokEvent(t.Context(), other, grokResource("cursor"))
	assert.Equal(t, 10, *other.InputTokens)
	assert.Empty(t, other.Pwd)

	// Any service name detection takes for Grok Build is normalized
	variant := &model.AICodeOtelEvent{InputTokens: new(10), CacheReadTokens: new(4)}
	p.normalizeGrokEvent(t.Context(), variant, grokResource("Grok-CLI-headless"))
	assert.Equal(t, 6, *variant.InputTokens)
}

func TestGrokSessionCwdForgetsPastTheCap(t *testing.T) {
	read := readGrokSessionCwd
	t.Cleanup(func() { readGrokSessionCwd = read })
	readGrokSessionCwd = func(_ []string, id string) string { return "/work/" + id }

	p := NewAICodeOtelProcessor(model.ShellTimeConfig{})
	for i := range grokCwdMaxSessions + 1 {
		p.grokSessionCwd(t.Context(), strconv.Itoa(i))
	}
	kept := 0
	p.grokCwds.Range(func(any, any) bool { kept++; return true })
	assert.Equal(t, 1, kept)
	assert.Equal(t, "/work/0", p.grokSessionCwd(t.Context(), "0"))
}

func TestGrokSessionCwdHungDisk(t *testing.T) {
	timeout, read := grokCwdTimeout, readGrokSessionCwd
	t.Cleanup(func() { grokCwdTimeout, readGrokSessionCwd = timeout, read })
	grokCwdTimeout = 50 * time.Millisecond

	var reads atomic.Int32
	release := make(chan struct{})
	readGrokSessionCwd = func([]string, string) string {
		reads.Add(1)
		<-release
		return "/work/app"
	}

	p := NewAICodeOtelProcessor(model.ShellTimeConfig{})
	assert.Empty(t, p.grokSessionCwd(t.Context(), "s1"))

	// Later records neither wait for the stuck read nor start another
	grokCwdTimeout = time.Minute
	assert.Empty(t, p.grokSessionCwd(t.Context(), "s1"))
	assert.EqualValues(t, 1, reads.Load())

	// Its answer is kept once it returns
	close(release)
	require.Eventually(t, func() bool {
		_, ok := p.grokCwds.Load("s1")
		return ok
	}, 5*time.Second, time.Millisecond)
	assert.Equal(t, "/work/app", p.grokSessionCwd(t.Context(), "s1"))
	assert.EqualValues(t, 1, reads.Load())
}

func TestGrokSessionCwdSharesOneRead(t *testing.T) {
	read := readGrokSessionCwd
	t.Cleanup(func() { readGrokSessionCwd = read })

	var reads atomic.Int32
	release := make(chan struct{})
	readGrokSessionCwd = func([]string, string) string {
		reads.Add(1)
		<-release
		return "/work/app"
	}

	p := NewAICodeOtelProcessor(model.ShellTimeConfig{})
	cwds := make(chan string, 8)
	for range cap(cwds) {
		go func() { cwds <- p.grokSessionCwd(t.Context(), "s1") }()
	}
	require.Eventually(t, func() bool { return reads.Load() == 1 }, 5*time.Second, time.Millisecond)
	close(release)
	for range cap(cwds) {
		assert.Equal(t, "/work/app", <-cwds)
	}
	assert.EqualValues(t, 1, reads.Load())
}

func TestGrokToolDecisionIsNoEditDecision(t *testing.T) {
	assert.Empty(t, mapMetricName("grok_code.tool.decision"))
}
