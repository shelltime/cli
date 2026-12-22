package daemon

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/malamtime/cli/model"
)

// grokServiceName is the service.name Grok Build's terminal UI and headless runs report.
const grokServiceName = "grok-cli"

// isGrokService reports whether a service.name is Grok Build's, in any case and with any suffix a
// later release may add. A "cursor" service has the same client type but isn't known to share Grok
// Build's token counts, so it isn't one.
func isGrokService(serviceName string) bool {
	return strings.Contains(strings.ToLower(serviceName), "grok")
}

const (
	grokUserQueryOpen  = "<user_query>"
	grokUserQueryClose = "</user_query>"
)

// normalizeGrokEvent brings a record Grok Build exported to the meaning the server gives the
// cursor client type, the same as the hooks and the backfill send. Only log records need it: the
// grok_code.token.usage metric's input includes the cached tokens too, but the server takes no
// token or cost total from metrics, so those keep the values Grok Build exported.
func (p *AICodeOtelProcessor) normalizeGrokEvent(ctx context.Context, event *model.AICodeOtelEvent, res *otelResource) {
	if !isGrokService(res.attrs.ServiceName) {
		return
	}
	if prompt := unwrapGrokPrompt(event.Prompt); prompt != event.Prompt {
		// prompt_length counts the wrapper too
		if event.PromptLength != nil {
			event.PromptLength = new(max(*event.PromptLength-(len(event.Prompt)-len(prompt)), 0))
		}
		event.Prompt = prompt
	}
	event.InputTokens = model.UncachedInputTokens(event.InputTokens, event.CacheReadTokens, event.CacheCreationTokens)

	// Grok Build never exports its working directory, but keeps each session in a folder named
	// after it.
	if event.Pwd == "" {
		event.Pwd = p.grokSessionCwd(ctx, event.SessionID)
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

// grokCwdTimeout is how long a record waits for its session's folder to be read from disk. It
// is a variable so tests can shorten it.
var grokCwdTimeout = time.Second

// grokCwdMaxSessions caps how many sessions' folders are remembered. Past it all are forgotten: a
// session still running is read again with its next record.
const grokCwdMaxSessions = 1024

// readGrokSessionCwd reads a session's folder from disk; tests replace it.
var readGrokSessionCwd = model.GrokSessionCwd

// grokCwdLookup is one read of a session's folder, shared by the records that need it.
type grokCwdLookup struct {
	done chan struct{}
	cwd  string // set before done is closed
	// overdue marks a read that outlived grokCwdTimeout, as on a hung mount: until it returns,
	// the session's other records go on without a folder instead of each waiting for it.
	overdue atomic.Bool
}

// grokSessionCwd returns the working directory of a local Grok Build session, or "". A session
// that isn't on disk yet is looked up again with its next record: a miss isn't remembered, since
// the folder can appear a moment after the first event and a scan is cheap (0.2 ms for 100
// project folders).
func (p *AICodeOtelProcessor) grokSessionCwd(ctx context.Context, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	if cwd, ok := p.grokCwds.Load(sessionID); ok {
		return cwd.(string)
	}

	lookup := &grokCwdLookup{done: make(chan struct{})}
	if running, ok := p.grokCwdLookups.LoadOrStore(sessionID, lookup); ok {
		lookup = running.(*grokCwdLookup)
	} else {
		// A read stuck in the kernel ignores any context, so it gets its own goroutine and the
		// waiting stops instead.
		read, roots := readGrokSessionCwd, model.GrokSessionRoots()
		go func() {
			defer close(lookup.done)
			lookup.cwd = read(roots, sessionID)
			if lookup.cwd != "" {
				if p.grokCwdCount.Add(1) > grokCwdMaxSessions {
					p.grokCwds.Clear()
					p.grokCwdCount.Store(1)
				}
				p.grokCwds.Store(sessionID, lookup.cwd)
			}
			p.grokCwdLookups.Delete(sessionID)
		}()
	}
	if lookup.overdue.Load() {
		return ""
	}

	timer := time.NewTimer(grokCwdTimeout)
	defer timer.Stop()
	select {
	case <-lookup.done:
		return lookup.cwd
	case <-ctx.Done():
	case <-timer.C:
		lookup.overdue.Store(true)
	}
	return ""
}

// unwrapGrokPrompt takes off the <user_query> element Grok Build wraps what the user typed in.
// The server reads a prompt that is nothing but an XML element as one the agent's harness wrote
// and never counts or shows it as a prompt. Anything after the element isn't the user's, and a
// capped prompt may have lost its closing tag.
func unwrapGrokPrompt(prompt string) string {
	inner, ok := strings.CutPrefix(strings.TrimSpace(prompt), grokUserQueryOpen)
	if !ok {
		return prompt
	}
	if end := strings.LastIndex(inner, grokUserQueryClose); end >= 0 {
		inner = inner[:end]
	}
	return strings.TrimSpace(inner)
}
