package daemon

import (
	"context"
	"strings"

	"github.com/malamtime/cli/model"
)

// grokServiceName is the service.name Grok Build's terminal UI and headless runs report.
const grokServiceName = "grok-cli"

const (
	grokUserQueryOpen  = "<user_query>"
	grokUserQueryClose = "</user_query>"
)

// normalizeGrokEvent brings a record Grok Build exported to the meaning the server gives the
// cursor client type, the same as the hooks and the backfill send.
func (p *AICodeOtelProcessor) normalizeGrokEvent(ctx context.Context, event *model.AICodeOtelEvent, res *otelResource) {
	if res.attrs.ServiceName != grokServiceName {
		return
	}
	event.Prompt = unwrapGrokPrompt(event.Prompt)
	event.InputTokens = model.UncachedInputTokens(event.InputTokens, event.CacheReadTokens, event.CacheCreationTokens)

	// Grok Build never exports its working directory, but keeps each session in a folder named
	// after it.
	if event.Pwd == "" {
		event.Pwd = p.grokSessionCwd(event.SessionID)
	}
	if event.Pwd == "" || p.repos == nil {
		return
	}
	if _, ok := event.Attributes[model.AICodeRepositoryAttribute]; ok {
		return
	}
	if repo := p.repos.Resolve(ctx, event.Pwd); repo.URL != "" {
		event.Attributes = setAttribute(event.Attributes, model.AICodeRepositoryAttribute, repo.URL)
	}
}

// grokSessionCwd returns the working directory of a local Grok Build session, or "". A session
// that isn't on disk yet is looked up again with its next record.
func (p *AICodeOtelProcessor) grokSessionCwd(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	if cwd, ok := p.grokCwds.Load(sessionID); ok {
		return cwd.(string)
	}
	cwd := model.GrokSessionCwd(model.GrokSessionRoots(), sessionID)
	if cwd != "" {
		p.grokCwds.Store(sessionID, cwd)
	}
	return cwd
}

// unwrapGrokPrompt takes off the <user_query> element Grok Build wraps what the user typed in.
// The server reads a prompt that is nothing but an XML element as one the agent's harness wrote
// and never counts or shows it as a prompt. A capped prompt may have lost its closing tag.
func unwrapGrokPrompt(prompt string) string {
	inner, ok := strings.CutPrefix(strings.TrimSpace(prompt), grokUserQueryOpen)
	if !ok {
		return prompt
	}
	return strings.TrimSpace(strings.TrimSuffix(inner, grokUserQueryClose))
}
