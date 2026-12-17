package commands

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/daemon"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"github.com/urfave/cli/v3"
)

type CCStatuslineTestSuite struct {
	suite.Suite
	mockConfig *model.MockConfigService
	origConfig model.ConfigService
	socketPath string
	listener   net.Listener
}

func (s *CCStatuslineTestSuite) SetupTest() {
	s.origConfig = configService
	s.mockConfig = model.NewMockConfigService(s.T())
	configService = s.mockConfig

	s.socketPath = filepath.Join(os.TempDir(), "test-statusline.sock")
	os.Remove(s.socketPath)
}

func (s *CCStatuslineTestSuite) TearDownTest() {
	configService = s.origConfig
	if s.listener != nil {
		s.listener.Close()
	}
	os.Remove(s.socketPath)
}

// getDaemonInfoWithFallback Tests

func (s *CCStatuslineTestSuite) TestGetDaemonInfo_UsesDaemonWhenAvailable() {
	// Start mock daemon socket
	listener, err := net.Listen("unix", s.socketPath)
	assert.NoError(s.T(), err)
	s.listener = listener

	expectedCost := 15.67
	expectedSessionSeconds := 3600
	expectedBranch := "main"
	expectedDirty := true
	go func() {
		conn, _ := listener.Accept()
		defer conn.Close()

		var msg daemon.SocketMessage
		json.NewDecoder(conn).Decode(&msg)

		response := daemon.CCInfoResponse{
			TotalCostUSD:        expectedCost,
			TotalSessionSeconds: expectedSessionSeconds,
			TimeRange:           "today",
			CachedAt:            time.Now(),
			GitBranch:           expectedBranch,
			GitDirty:            expectedDirty,
		}
		json.NewEncoder(conn).Encode(response)
	}()

	time.Sleep(10 * time.Millisecond)

	config := model.ShellTimeConfig{
		SocketPath: s.socketPath,
	}

	result := getDaemonInfoWithFallback(context.Background(), config, "/some/path", "")

	assert.Equal(s.T(), expectedCost, result.Cost)
	assert.Equal(s.T(), expectedSessionSeconds, result.SessionSeconds)
	assert.Equal(s.T(), expectedBranch, result.GitBranch)
	assert.Equal(s.T(), expectedDirty, result.GitDirty)
}

func (s *CCStatuslineTestSuite) TestGetDaemonInfo_FallbackWhenDaemonUnavailable() {
	// No socket exists, should fall back to cached API
	config := model.ShellTimeConfig{
		SocketPath: "/nonexistent/socket.sock",
		Token:      "", // No token means FetchDailyStatsCached returns zero values
	}

	result := getDaemonInfoWithFallback(context.Background(), config, "", "")

	// Should return zero values (from cache fallback with no token)
	assert.Equal(s.T(), float64(0), result.Cost)
	assert.Equal(s.T(), 0, result.SessionSeconds)
	assert.Empty(s.T(), result.GitBranch)
	assert.False(s.T(), result.GitDirty)
}

func (s *CCStatuslineTestSuite) TestGetDaemonInfo_FallbackOnDaemonError() {
	// Start mock daemon that returns error
	listener, err := net.Listen("unix", s.socketPath)
	assert.NoError(s.T(), err)
	s.listener = listener

	go func() {
		conn, _ := listener.Accept()
		// Close immediately to cause error
		conn.Close()
	}()

	time.Sleep(10 * time.Millisecond)

	config := model.ShellTimeConfig{
		SocketPath: s.socketPath,
		Token:      "", // No token
	}

	result := getDaemonInfoWithFallback(context.Background(), config, "", "")

	// Should fall back and return zero values
	assert.Equal(s.T(), float64(0), result.Cost)
	assert.Equal(s.T(), 0, result.SessionSeconds)
	assert.Empty(s.T(), result.GitBranch)
	assert.False(s.T(), result.GitDirty)
}

func (s *CCStatuslineTestSuite) TestGetDaemonInfo_UsesDefaultSocketPath() {
	// Test that default socket path is used when config is empty
	config := model.ShellTimeConfig{
		SocketPath: "", // Empty path - should use model.DefaultSocketPath
		Token:      "",
	}

	// This should use model.DefaultSocketPath internally
	// Since no daemon is running at the default path, it will fall back to cached API
	// The function should not panic and should return a valid result struct
	result := getDaemonInfoWithFallback(context.Background(), config, "", "")

	// We can't assert on exact values since the global cache might have data
	// from previous tests. Just verify the function returns without error
	// and returns non-negative values
	assert.GreaterOrEqual(s.T(), result.Cost, float64(0))
	assert.GreaterOrEqual(s.T(), result.SessionSeconds, 0)
}

// formatStatuslineOutput Tests

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_AllValues() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
	})

	// Should contain all components
	assert.Contains(s.T(), output, "🌿 main")
	assert.Contains(s.T(), output, "🤖 claude-opus-4")
	assert.Contains(s.T(), output, "$1.23")
	assert.Contains(s.T(), output, "$4.56")
	assert.Contains(s.T(), output, "1h1m") // Session time (3661 seconds = 1h 1m 1s)
	assert.Contains(s.T(), output, "75%")  // Context percentage
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_WithDirtyBranch() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "feature/test",
		GitDirty:       true,
	})

	// Should contain branch with asterisk for dirty
	assert.Contains(s.T(), output, "🌿 feature/test*")
	assert.Contains(s.T(), output, "🤖 claude-opus-4")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_NoBranch() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
	})

	// Should show "-" for no branch
	assert.Contains(s.T(), output, "🌿 -")
	assert.Contains(s.T(), output, "🤖 claude-opus-4")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_ZeroDailyCost() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-sonnet",
		SessionCost:    0.50,
		SessionSeconds: 300,
		ContextPercent: 50.0,
		GitBranch:      "main",
	})

	// Should show "-" for zero daily cost
	assert.Contains(s.T(), output, "📊 -")
	assert.Contains(s.T(), output, "5m0s") // Session time (300 seconds = 5m)
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_ZeroSessionSeconds() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-sonnet",
		SessionCost:    0.50,
		DailyCost:      1.0,
		ContextPercent: 50.0,
		GitBranch:      "main",
	})

	// Should show "-" for zero session seconds
	assert.Contains(s.T(), output, "⏱️ -")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_HighContextPercentage() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "test-model",
		SessionCost:    1.0,
		DailyCost:      1.0,
		SessionSeconds: 60,
		ContextPercent: 85.0,
		GitBranch:      "main",
	})

	// Should contain the percentage (color codes may vary)
	assert.Contains(s.T(), output, "85%")
	assert.Contains(s.T(), output, "1m0s")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_LowContextPercentage() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "test-model",
		SessionCost:    1.0,
		DailyCost:      1.0,
		SessionSeconds: 45,
		ContextPercent: 25.0,
		GitBranch:      "main",
	})

	// Should contain the percentage
	assert.Contains(s.T(), output, "25%")
	assert.Contains(s.T(), output, "45s")
}

// formatSessionDuration Tests

func (s *CCStatuslineTestSuite) TestFormatSessionDuration_Seconds() {
	result := formatSessionDuration(45)
	assert.Equal(s.T(), "45s", result)
}

func (s *CCStatuslineTestSuite) TestFormatSessionDuration_Minutes() {
	result := formatSessionDuration(125) // 2m 5s
	assert.Equal(s.T(), "2m5s", result)
}

func (s *CCStatuslineTestSuite) TestFormatSessionDuration_Hours() {
	result := formatSessionDuration(3665) // 1h 1m 5s
	assert.Equal(s.T(), "1h1m", result)
}

func (s *CCStatuslineTestSuite) TestFormatSessionDuration_Zero() {
	result := formatSessionDuration(0)
	assert.Equal(s.T(), "0s", result)
}

// calculateContextPercent Tests

func (s *CCStatuslineTestSuite) TestCalculateContextPercent_ZeroContextWindowSize() {
	cw := model.CCStatuslineContextWindow{
		ContextWindowSize: 0,
		TotalInputTokens:  1000,
		TotalOutputTokens: 500,
	}

	percent := calculateContextPercent(cw)

	assert.Equal(s.T(), float64(0), percent)
}

func (s *CCStatuslineTestSuite) TestCalculateContextPercent_WithCurrentUsage() {
	cw := model.CCStatuslineContextWindow{
		ContextWindowSize: 100000,
		CurrentUsage: &model.CCStatuslineContextUsage{
			InputTokens:              10000,
			OutputTokens:             5000,
			CacheCreationInputTokens: 2000,
			CacheReadInputTokens:     3000,
		},
	}

	percent := calculateContextPercent(cw)

	// (10000 + 5000 + 2000 + 3000) / 100000 * 100 = 20%
	assert.Equal(s.T(), float64(20), percent)
}

func (s *CCStatuslineTestSuite) TestCalculateContextPercent_WithoutCurrentUsage() {
	cw := model.CCStatuslineContextWindow{
		ContextWindowSize: 100000,
		TotalInputTokens:  30000,
		TotalOutputTokens: 20000,
		CurrentUsage:      nil,
	}

	percent := calculateContextPercent(cw)

	// (30000 + 20000) / 100000 * 100 = 50%
	assert.Equal(s.T(), float64(50), percent)
}

// formatQuotaPart Tests

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_NilValues() {
	result := formatQuotaPart(nil, nil, "")
	assert.Contains(s.T(), result, "🚦 -")
}

// Plans without a 5-hour limit: show the 7-day window alone, colored by it.
func (s *CCStatuslineTestSuite) TestFormatQuotaPart_NoFiveHourWindow() {
	sd := 31.0
	result := formatQuotaPart(nil, &sd, "")
	assert.Contains(s.T(), result, color.Green.Sprint("🚦 7d:31%"))
	assert.NotContains(s.T(), result, "5h")
	assert.Contains(s.T(), result, "claude.ai/settings/usage")

	sd = 85.0
	result = formatQuotaPart(nil, &sd, "oauth")
	assert.Contains(s.T(), result, color.Red.Sprint("🚦 7d:85%"))
	assert.NotContains(s.T(), result, "err:")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_NoSevenDayWindow() {
	fh := 55.0
	result := formatQuotaPart(&fh, nil, "")
	assert.Contains(s.T(), result, color.Yellow.Sprint("🚦 5h:55%"))
	assert.NotContains(s.T(), result, "7d")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_BothWindows() {
	fh := 45.0
	sd := 85.0
	result := formatQuotaPart(&fh, &sd, "")
	assert.Contains(s.T(), result, color.Red.Sprint("🚦 5h:45% 7d:85%"))
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_LowUtilization() {
	fh := 10.0
	sd := 20.0
	result := formatQuotaPart(&fh, &sd, "")
	assert.Contains(s.T(), result, "5h:10%")
	assert.Contains(s.T(), result, "7d:20%")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_MediumUtilization() {
	fh := 55.0
	sd := 30.0
	result := formatQuotaPart(&fh, &sd, "")
	assert.Contains(s.T(), result, "5h:55%")
	assert.Contains(s.T(), result, "7d:30%")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_HighUtilization() {
	fh := 45.0
	sd := 85.0
	result := formatQuotaPart(&fh, &sd, "")
	assert.Contains(s.T(), result, "5h:45%")
	assert.Contains(s.T(), result, "7d:85%")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_ContainsLink() {
	// Nil case
	result := formatQuotaPart(nil, nil, "")
	assert.Contains(s.T(), result, "claude.ai/settings/usage")
	assert.Contains(s.T(), result, "\033]8;;")

	// With values
	fh := 45.0
	sd := 23.0
	result = formatQuotaPart(&fh, &sd, "")
	assert.Contains(s.T(), result, "claude.ai/settings/usage")
	assert.Contains(s.T(), result, "\033]8;;")
	assert.Contains(s.T(), result, "5h:45%")
	assert.Contains(s.T(), result, "7d:23%")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_WithError() {
	result := formatQuotaPart(nil, nil, "oauth")
	assert.Contains(s.T(), result, "🚦 err:oauth")
	assert.Contains(s.T(), result, "claude.ai/settings/usage")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_WithAPIError() {
	result := formatQuotaPart(nil, nil, "api:403")
	assert.Contains(s.T(), result, "🚦 err:api:403")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_WithScopeError() {
	// Token lacks the user:profile scope (e.g. a setup-token); show a clear, actionable label.
	result := formatQuotaPart(nil, nil, "api:scope")
	assert.Contains(s.T(), result, "🚦 err:api:scope")
}

func (s *CCStatuslineTestSuite) TestFormatQuotaPart_ErrorIgnoredWhenDataPresent() {
	fh := 10.0
	sd := 20.0
	// When data is present, error should not appear (data takes priority)
	result := formatQuotaPart(&fh, &sd, "oauth")
	assert.Contains(s.T(), result, "5h:10%")
	assert.NotContains(s.T(), result, "err:")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_SessionCostWithLink() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		UserLogin:      "testuser",
		WebEndpoint:    "https://shelltime.xyz",
		SessionID:      "session-abc123",
	})

	// Should contain OSC8 link wrapping session cost
	assert.Contains(s.T(), output, "shelltime.xyz/users/testuser/coding-agent/session/session-abc123")
	assert.Contains(s.T(), output, "\033]8;;")
	assert.Contains(s.T(), output, "$1.23")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_SessionCostWithoutLink() {
	// No userLogin - should not have link
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		WebEndpoint:    "https://shelltime.xyz",
		SessionID:      "session-abc123",
	})
	assert.Contains(s.T(), output, "$1.23")
	assert.NotContains(s.T(), output, "coding-agent/session/")

	// No sessionID - should not have link
	output = formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		UserLogin:      "testuser",
		WebEndpoint:    "https://shelltime.xyz",
	})
	assert.Contains(s.T(), output, "$1.23")
	assert.NotContains(s.T(), output, "coding-agent/session/")

	// No webEndpoint - should not have link
	output = formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		UserLogin:      "testuser",
		SessionID:      "session-abc123",
	})
	assert.Contains(s.T(), output, "$1.23")
	assert.NotContains(s.T(), output, "coding-agent/session/")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_TimeWithProfileLink() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		UserLogin:      "testuser",
		WebEndpoint:    "https://shelltime.xyz",
		SessionID:      "session-abc123",
	})

	// Should contain OSC8 link wrapping time section to user profile
	assert.Contains(s.T(), output, "shelltime.xyz/users/testuser")
	assert.Contains(s.T(), output, "1h1m")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_TimeWithoutProfileLink() {
	// No userLogin - should not have profile link on time
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		WebEndpoint:    "https://shelltime.xyz",
		SessionID:      "session-abc123",
	})
	assert.Contains(s.T(), output, "1h1m")
	// The time section should not contain a link to users/ profile
	// Count occurrences of "shelltime.xyz/users/" - should only be in session cost and daily cost links
	assert.NotContains(s.T(), output, "shelltime.xyz/users//")

	// No webEndpoint - should not have profile link on time
	output = formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		UserLogin:      "testuser",
		SessionID:      "session-abc123",
	})
	assert.Contains(s.T(), output, "1h1m")
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_WithQuota() {
	fh := 45.0
	sd := 23.0
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
		FiveHourUtil:   &fh,
		SevenDayUtil:   &sd,
	})

	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		assert.Contains(s.T(), output, "5h:45%")
		assert.Contains(s.T(), output, "7d:23%")
		assert.Contains(s.T(), output, "🚦")
	} else {
		assert.NotContains(s.T(), output, "🚦")
	}
}

func (s *CCStatuslineTestSuite) TestFormatStatuslineOutput_WithoutQuota() {
	output := formatStatuslineOutput(statuslineParams{
		ModelName:      "claude-opus-4",
		SessionCost:    1.23,
		DailyCost:      4.56,
		SessionSeconds: 3661,
		ContextPercent: 75.0,
		GitBranch:      "main",
	})

	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		assert.Contains(s.T(), output, "🚦 -")
	} else {
		assert.NotContains(s.T(), output, "🚦")
	}
}

func (s *CCStatuslineTestSuite) TestGetDaemonInfo_PropagatesRateLimitFields() {
	listener, err := net.Listen("unix", s.socketPath)
	assert.NoError(s.T(), err)
	s.listener = listener

	fh := 45.0
	sd := 23.0
	go func() {
		conn, _ := listener.Accept()
		defer conn.Close()

		var msg daemon.SocketMessage
		json.NewDecoder(conn).Decode(&msg)

		response := daemon.CCInfoResponse{
			TotalCostUSD:        1.23,
			TotalSessionSeconds: 100,
			TimeRange:           "today",
			CachedAt:            time.Now(),
			GitBranch:           "main",
			FiveHourUtilization: &fh,
			SevenDayUtilization: &sd,
		}
		json.NewEncoder(conn).Encode(response)
	}()

	time.Sleep(10 * time.Millisecond)

	config := model.ShellTimeConfig{
		SocketPath: s.socketPath,
	}

	result := getDaemonInfoWithFallback(context.Background(), config, "/some/path", "")

	assert.NotNil(s.T(), result.FiveHourUtilization)
	assert.NotNil(s.T(), result.SevenDayUtilization)
	assert.Equal(s.T(), 45.0, *result.FiveHourUtilization)
	assert.Equal(s.T(), 23.0, *result.SevenDayUtilization)
}

func TestCCStatuslineTestSuite(t *testing.T) {
	suite.Run(t, new(CCStatuslineTestSuite))
}

// --- commandCCStatusline action (feeds JSON via a replaced os.Stdin) ----------

// withStdin replaces os.Stdin with a pipe carrying the given bytes for the
// duration of the test, restoring it afterwards.
func withStdin(t *testing.T, payload []byte) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	orig := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		r.Close()
	})
	// Write the payload and close the writer so the reader sees EOF.
	go func() {
		_, _ = w.Write(payload)
		w.Close()
	}()
}

func (s *CCStatuslineTestSuite) TestCommandCCStatusline_ValidInput() {
	input := model.CCStatuslineInput{
		SessionID: "sess-1",
		Model:     model.CCStatuslineModel{DisplayName: "claude-opus-4"},
		Cost:      model.CCStatuslineCost{TotalCostUSD: 1.5},
		ContextWindow: model.CCStatuslineContextWindow{
			ContextWindowSize: 100000,
			TotalInputTokens:  20000,
			TotalOutputTokens: 5000,
		},
		// Empty Cwd avoids touching a real git repo during the fallback path.
		Cwd: "",
	}
	payload, err := json.Marshal(input)
	s.Require().NoError(err)
	withStdin(s.T(), payload)

	// No token + nonexistent socket -> getDaemonInfoWithFallback returns fast.
	s.mockConfig.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		SocketPath: "/nonexistent/socket.sock",
		Token:      "",
	}, nil)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{CCStatuslineCommand}}
	err = app.Run(context.Background(), []string{"t", "statusline"})
	s.Require().NoError(err)
}

func (s *CCStatuslineTestSuite) TestCommandCCStatusline_InvalidJSONFallsBack() {
	withStdin(s.T(), []byte("this is not json\n"))
	// On unmarshal failure the action prints a fallback line and returns nil
	// WITHOUT reading config, so no mock expectation is set.
	app := &cli.Command{Name: "t", Commands: []*cli.Command{CCStatuslineCommand}}
	err := app.Run(context.Background(), []string{"t", "statusline"})
	s.Require().NoError(err)
}
