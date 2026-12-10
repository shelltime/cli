package model

import "github.com/malamtime/cli/agenthook"

// ApplyAgentHookPrivacy applies the user's privacy settings to a Cursor or Antigravity hook
// event before it leaves the machine, in this order:
//
//  1. a command matching an exclude pattern is dropped, with the prompt, tool input,
//     response and error that may repeat it, and the event is marked excluded;
//  2. the value of a `shelltime vault set --value=…` is hidden, whatever the settings
//     (RedactAgentHookVaultValues);
//  3. with data masking on (the default), tokens are masked in the prompt, response,
//     command, tool input and error;
//  4. with agentHooks.sendContent off, the prompt, response, tool input and error text and
//     the paths of the files attached to a prompt are dropped.
//
// It can run more than once on the same event.
func ApplyAgentHookPrivacy(ev *agenthook.Event, cfg ShellTimeConfig) {
	if ev == nil {
		return
	}
	if ev.Command != "" && ShouldExcludeCommand(ev.Command, cfg.Exclude) {
		ev.Command = ""
		ev.Prompt = ""
		ev.ToolInput = ""
		ev.Response = ""
		ev.Error = ""
		ev.PullRequestURLs = nil
		ev.SetMetadata("excluded", true)
	}
	RedactAgentHookVaultValues(ev)
	if cfg.DataMasking == nil || *cfg.DataMasking {
		for _, field := range []*string{&ev.Prompt, &ev.Response, &ev.Command, &ev.ToolInput, &ev.Error} {
			if *field != "" {
				*field = MaskSensitiveTokens(*field)
			}
		}
	}
	if !cfg.AgentHooksSendContent() {
		ev.Prompt = ""
		ev.Response = ""
		ev.ToolInput = ""
		ev.Error = ""
		delete(ev.Metadata, "attachments")
	}
}

// RedactAgentHookVaultValues hides the value of a `shelltime vault set --value=…` the agent
// ran, in the command, the tool input, the prompt, the response and the error. hook-ingest
// runs it before handing the event to the daemon, and ApplyAgentHookPrivacy again.
func RedactAgentHookVaultValues(ev *agenthook.Event) {
	if ev == nil {
		return
	}
	ev.Command = RedactVaultValue(ev.Command)
	ev.ToolInput = RedactVaultText(ev.ToolInput)
	ev.Prompt = RedactVaultText(ev.Prompt)
	ev.Response = RedactVaultText(ev.Response)
	ev.Error = RedactVaultText(ev.Error)
}
