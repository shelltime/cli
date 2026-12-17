package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/urfave/cli/v3"
)

const claudeUsageURL = "https://claude.ai/settings/usage"

func wrapOSC8Link(url, text string) string {
	return fmt.Sprintf("\033]8;;%s\033\\%s\033]8;;\033\\", url, text)
}

var CCStatuslineCommand = &cli.Command{
	Name:         "statusline",
	Usage:        "Output statusline for Claude Code (reads JSON from stdin)",
	Action:       commandCCStatusline,
	StopOnNthArg: flagsEndAtFirstArg,
}

// ccStatuslineResult combines daily stats with git info from daemon
type ccStatuslineResult struct {
	Cost                float64
	SessionSeconds      int
	GitBranch           string
	GitDirty            bool
	FiveHourUtilization *float64
	SevenDayUtilization *float64
	QuotaError          string
	UserLogin           string
	WebEndpoint         string
}

func commandCCStatusline(ctx context.Context, c *cli.Command) error {
	// Hard timeout for entire operation - statusline must be fast
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()

	// Read from stdin
	input, err := readStdinWithTimeout(ctx)
	if err != nil {
		outputFallback()
		return nil
	}

	// Parse input
	var data model.CCStatuslineInput
	if err := json.Unmarshal(input, &data); err != nil {
		outputFallback()
		return nil
	}

	// Calculate context percentage
	contextPercent := calculateContextPercent(data.ContextWindow)

	// Get daily stats and git info - try daemon first, fallback to direct API
	var result ccStatuslineResult
	config, err := configService.ReadConfigFile(ctx)
	if err == nil {
		// Send session-project mapping via daemon socket (fire-and-forget, ~1ms)
		if data.SessionID != "" {
			projectPath := ""
			if data.Workspace != nil {
				projectPath = data.Workspace.CurrentDir
				if projectPath == "" {
					projectPath = data.Workspace.ProjectDir
				}
			}
			if projectPath != "" {
				socketPath := config.SocketPath
				if socketPath == "" {
					socketPath = model.DefaultSocketPath
				}
				daemon.SendSessionProject(socketPath, data.SessionID, projectPath)
			}
		}

		result = getDaemonInfoWithFallback(ctx, config, data.Cwd, data.Version)
	}

	// Format and output
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      data.Model.DisplayName,
		SessionCost:    data.Cost.TotalCostUSD,
		DailyCost:      result.Cost,
		SessionSeconds: result.SessionSeconds,
		ContextPercent: contextPercent,
		GitBranch:      result.GitBranch,
		GitDirty:       result.GitDirty,
		FiveHourUtil:   result.FiveHourUtilization,
		SevenDayUtil:   result.SevenDayUtilization,
		QuotaError:     result.QuotaError,
		UserLogin:      result.UserLogin,
		WebEndpoint:    result.WebEndpoint,
		SessionID:      data.SessionID,
	})
	fmt.Println(output)

	return nil
}

func readStdinWithTimeout(ctx context.Context) ([]byte, error) {
	return readWithTimeout(ctx, os.Stdin, 0)
}

// errInputTooLarge is returned by readWithTimeout for input over its limit, with the first
// limit bytes.
var errInputTooLarge = errors.New("input too large")

// readWithTimeout reads r to its end, or returns ctx's error once ctx ends first. A positive
// limit makes more than limit bytes an error: errInputTooLarge, returned with the first limit
// bytes, and the rest left unread.
func readWithTimeout(ctx context.Context, r io.Reader, limit int64) ([]byte, error) {
	type result struct {
		data []byte
		err  error
	}
	resultCh := make(chan result, 1)

	go func() {
		src := r
		if limit > 0 {
			src = io.LimitReader(r, limit+1)
		}
		data, err := io.ReadAll(src)
		if err != nil {
			resultCh <- result{err: err}
			return
		}
		if limit > 0 && int64(len(data)) > limit {
			resultCh <- result{data: data[:limit], err: errInputTooLarge}
			return
		}
		resultCh <- result{data: data}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-resultCh:
		return res.data, res.err
	}
}

func calculateContextPercent(cw model.CCStatuslineContextWindow) float64 {
	if cw.ContextWindowSize == 0 {
		return 0
	}

	// Use current_usage if available for accurate context window state
	if cw.CurrentUsage != nil {
		currentTokens := cw.CurrentUsage.InputTokens +
			cw.CurrentUsage.OutputTokens +
			cw.CurrentUsage.CacheCreationInputTokens +
			cw.CurrentUsage.CacheReadInputTokens
		return float64(currentTokens) / float64(cw.ContextWindowSize) * 100
	}

	// Fallback to total tokens
	currentTokens := cw.TotalInputTokens + cw.TotalOutputTokens
	return float64(currentTokens) / float64(cw.ContextWindowSize) * 100
}

type statuslineParams struct {
	ModelName      string
	SessionCost    float64
	DailyCost      float64
	SessionSeconds int
	ContextPercent float64
	GitBranch      string
	GitDirty       bool
	FiveHourUtil   *float64
	SevenDayUtil   *float64
	QuotaError     string
	UserLogin      string
	WebEndpoint    string
	SessionID      string
}

func formatStatuslineOutput(p statuslineParams) string {
	var parts []string

	// Git info FIRST (green)
	if p.GitBranch != "" {
		gitStr := p.GitBranch
		if p.GitDirty {
			gitStr += "*"
		}
		parts = append(parts, color.Green.Sprintf("🌿 %s", gitStr))
	} else {
		parts = append(parts, color.Gray.Sprint("🌿 -"))
	}

	// Model name
	modelStr := fmt.Sprintf("🤖 %s", p.ModelName)
	parts = append(parts, modelStr)

	// Session cost (cyan) - clickable link to session page when user login and session ID are available
	sessionStr := color.Cyan.Sprintf("💰 $%.2f", p.SessionCost)
	if p.UserLogin != "" && p.WebEndpoint != "" && p.SessionID != "" {
		url := fmt.Sprintf("%s/users/%s/coding-agent/session/%s", p.WebEndpoint, p.UserLogin, p.SessionID)
		sessionStr = wrapOSC8Link(url, sessionStr)
	}
	parts = append(parts, sessionStr)

	// Daily cost (yellow) - clickable link to coding agent page when user login is available
	if p.DailyCost > 0 {
		dailyStr := color.Yellow.Sprintf("📊 $%.2f", p.DailyCost)
		if p.UserLogin != "" && p.WebEndpoint != "" {
			url := fmt.Sprintf("%s/users/%s/coding-agent/claude-code", p.WebEndpoint, p.UserLogin)
			dailyStr = wrapOSC8Link(url, dailyStr)
		}
		parts = append(parts, dailyStr)
	} else {
		parts = append(parts, color.Gray.Sprint("📊 -"))
	}

	// Quota utilization (macOS: Keychain, Linux: ~/.claude/.credentials.json)
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		parts = append(parts, formatQuotaPart(p.FiveHourUtil, p.SevenDayUtil, p.QuotaError))
	}

	// AI agent time (magenta) - clickable link to user profile
	if p.SessionSeconds > 0 {
		timeStr := color.Magenta.Sprintf("⏱️ %s", formatSessionDuration(p.SessionSeconds))
		if p.UserLogin != "" && p.WebEndpoint != "" {
			url := fmt.Sprintf("%s/users/%s", p.WebEndpoint, p.UserLogin)
			timeStr = wrapOSC8Link(url, timeStr)
		}
		parts = append(parts, timeStr)
	} else {
		parts = append(parts, color.Gray.Sprint("⏱️ -"))
	}

	// Context percentage with color coding
	var contextStr string
	switch {
	case p.ContextPercent >= 80:
		contextStr = color.Red.Sprintf("📈 %.0f%%", p.ContextPercent)
	case p.ContextPercent >= 50:
		contextStr = color.Yellow.Sprintf("📈 %.0f%%", p.ContextPercent)
	default:
		contextStr = color.Green.Sprintf("📈 %.0f%%", p.ContextPercent)
	}
	parts = append(parts, contextStr)

	return strings.Join(parts, " | ")
}

// formatQuotaPart formats the rate limit quota section of the statusline.
// It shows the windows the account has (plans without a 5-hour limit show only 7d),
// colored by the highest utilization among them.
func formatQuotaPart(fiveHourUtil, sevenDayUtil *float64, quotaError string) string {
	windows := []struct {
		label string
		util  *float64
	}{{"5h", fiveHourUtil}, {"7d", sevenDayUtil}}

	var shown []string
	maxUtil := 0.0
	for _, w := range windows {
		if w.util == nil {
			continue
		}
		shown = append(shown, fmt.Sprintf("%s:%.0f%%", w.label, *w.util))
		maxUtil = max(maxUtil, *w.util)
	}

	if len(shown) == 0 {
		if quotaError != "" {
			return wrapOSC8Link(claudeUsageURL, color.Red.Sprintf("🚦 err:%s", quotaError))
		}
		return wrapOSC8Link(claudeUsageURL, color.Gray.Sprint("🚦 -"))
	}

	text := "🚦 " + strings.Join(shown, " ")

	var colored string
	switch {
	case maxUtil >= 80:
		colored = color.Red.Sprint(text)
	case maxUtil >= 50:
		colored = color.Yellow.Sprint(text)
	default:
		colored = color.Green.Sprint(text)
	}
	return wrapOSC8Link(claudeUsageURL, colored)
}

func outputFallback() {
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		quotaPart := wrapOSC8Link(claudeUsageURL, "🚦 -")
		fmt.Println(color.Gray.Sprint("🌿 - | 🤖 - | 💰 - | 📊 - | " + quotaPart + " | ⏱️ - | 📈 -%"))
	} else {
		fmt.Println(color.Gray.Sprint("🌿 - | 🤖 - | 💰 - | 📊 - | ⏱️ - | 📈 -%"))
	}
}

// formatSessionDuration formats seconds into a human-readable duration
func formatSessionDuration(totalSeconds int) string {
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60

	if hours > 0 {
		return fmt.Sprintf("%dh%dm", hours, minutes)
	}
	if minutes > 0 {
		return fmt.Sprintf("%dm%ds", minutes, seconds)
	}
	return fmt.Sprintf("%ds", seconds)
}

// getDaemonInfoWithFallback tries to get daily stats and git info from daemon first,
// falls back to direct API for stats if daemon is unavailable (git info only from daemon)
func getDaemonInfoWithFallback(ctx context.Context, config model.ShellTimeConfig, workingDir, claudeCodeVersion string) ccStatuslineResult {
	socketPath := config.SocketPath
	if socketPath == "" {
		socketPath = model.DefaultSocketPath
	}

	// Try daemon first (50ms timeout for fast path)
	if daemon.IsSocketReady(ctx, socketPath) {
		resp, err := daemon.RequestCCInfo(socketPath, daemon.CCInfoTimeRangeToday, workingDir, claudeCodeVersion, 50*time.Millisecond)
		if err == nil && resp != nil {
			return ccStatuslineResult{
				Cost:                resp.TotalCostUSD,
				SessionSeconds:      resp.TotalSessionSeconds,
				GitBranch:           resp.GitBranch,
				GitDirty:            resp.GitDirty,
				FiveHourUtilization: resp.FiveHourUtilization,
				SevenDayUtilization: resp.SevenDayUtilization,
				QuotaError:          resp.QuotaError,
				UserLogin:           resp.UserLogin,
				WebEndpoint:         config.WebEndpoint,
			}
		}
	}

	// Fallback to direct API for stats (no git info available without daemon)
	stats := model.FetchDailyStatsCached(ctx, config)
	return ccStatuslineResult{
		Cost:           stats.Cost,
		SessionSeconds: stats.SessionSeconds,
	}
}
