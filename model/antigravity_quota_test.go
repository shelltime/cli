package model

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// agyUsageSample is `agy usage --json` as Antigravity CLI prints it.
const agyUsageSample = `{"conversation_id":"","status":"SUCCESS","response":"Gemini Models\tWeekly Limit Remaining\t84%\t2026-12-08T15:18:15Z\n","duration_seconds":0,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":0},"command":{"name":"usage","data":{"description":"Within each group, models share a weekly limit and a 5-hour limit.","groups":[{"name":"Gemini Models","description":"Models within this group: Gemini 4 Neon, Gemini 4 Carbon","buckets":[{"id":"gemini-weekly","name":"Weekly Limit Remaining","description":"You have used some of your weekly limit, it will fully refresh in 6 days, 5 hours.","window":"weekly","remaining_fraction":0.8413210511207581,"reset_time":"2026-12-08T15:18:15Z"},{"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1,"reset_time":"2026-12-02T14:52:39Z"}]},{"name":"Claude and GPT models","description":"Models within this group: Claude Opus 5.5, Claude Sonnet 5.5","buckets":[{"id":"3p-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.5,"reset_time":"2026-12-05T13:59:49Z"},{"id":"3p-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}]}]}}}`

func TestParseAntigravityUsage(t *testing.T) {
	windows, err := ParseAntigravityUsage([]byte(agyUsageSample))
	require.NoError(t, err)
	require.Len(t, windows, 4)

	assert.Equal(t, "gemini-weekly", windows[0].LimitID)
	assert.Equal(t, "Weekly Limit Remaining", windows[0].LimitName)
	assert.Equal(t, "Gemini Models", windows[0].GroupName)
	assert.Equal(t, "Models within this group: Gemini 4 Neon, Gemini 4 Carbon", windows[0].GroupDescription)
	assert.Equal(t, 10080, windows[0].WindowDurationMinutes)
	assert.InDelta(t, 15.87, windows[0].UsagePercentage(), 0.01)
	assert.Equal(t, time.Date(2026, 12, 8, 15, 18, 15, 0, time.UTC), windows[0].ResetAt)

	assert.Equal(t, "gemini-5h", windows[1].LimitID)
	assert.Equal(t, 300, windows[1].WindowDurationMinutes)
	assert.Zero(t, windows[1].UsagePercentage())

	assert.Equal(t, "3p-weekly", windows[2].LimitID)
	assert.Equal(t, "Claude and GPT models", windows[2].GroupName)
	assert.InDelta(t, 50, windows[2].UsagePercentage(), 0.001)

	assert.Equal(t, "3p-5h", windows[3].LimitID)
	assert.True(t, windows[3].ResetAt.IsZero(), "the epoch means the window has not started")
}

func TestParseAntigravityUsage_SkipsNoiseAndBadBuckets(t *testing.T) {
	out := "A new version of agy is available.\n" + `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"G","buckets":[` +
		`{"id":"","window":"5h","remaining_fraction":1},` +
		`{"id":"no-fraction","window":"5h"},` +
		`{"id":"over","window":"2d","remaining_fraction":1.5,"reset_time":"not a time"},` +
		`{"id":"over","window":"5h","remaining_fraction":0}]}]}}}` + "\ntrailing"
	windows, err := ParseAntigravityUsage([]byte(out))
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, "over", windows[0].LimitID)
	assert.Equal(t, 2*24*60, windows[0].WindowDurationMinutes)
	assert.Equal(t, 1.0, windows[0].RemainingFraction, "clamped to 1")
	assert.Zero(t, windows[0].UsagePercentage())
	assert.True(t, windows[0].ResetAt.IsZero())
}

func TestParseAntigravityUsage_Failures(t *testing.T) {
	for name, out := range map[string]string{
		"not json":   "agy: command not found",
		"signed out": `{"status":"ERROR","response":"Please sign in with agy login"}`,
		"no data":    `{"status":"SUCCESS","command":{"name":"usage"}}`,
		"no buckets": `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"G","buckets":[]}]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseAntigravityUsage([]byte(out))
			require.Error(t, err)
			reason, ok := AntigravityQuotaSkipReason(err)
			assert.True(t, ok)
			assert.Equal(t, "agy_usage_unavailable", reason)
		})
	}

	_, err := ParseAntigravityUsage([]byte(`{"status":`))
	require.Error(t, err)
	_, ok := AntigravityQuotaSkipReason(err)
	assert.False(t, ok, "broken JSON is not an expected state")
}

func TestAgyWindowMinutes(t *testing.T) {
	for in, want := range map[string]int{
		"5h": 300, "weekly": 10080, "daily": 1440, "hourly": 60, "30m": 30, "7d": 10080,
		"1w": 10080, "2 hours": 120, "monthly": 0, "": 0,
	} {
		assert.Equal(t, want, agyWindowMinutes(in), in)
	}
}

func TestFetchAntigravityQuota(t *testing.T) {
	origLook, origRun := agyLookPathFunc, agyRunUsageFunc
	t.Cleanup(func() { agyLookPathFunc, agyRunUsageFunc = origLook, origRun })

	agyLookPathFunc = func() (string, error) { return "", ErrAgyNotInstalled }
	_, err := FetchAntigravityQuota(context.Background())
	reason, ok := AntigravityQuotaSkipReason(err)
	assert.True(t, ok)
	assert.Equal(t, "agy_not_installed", reason)

	var ranWith string
	agyLookPathFunc = func() (string, error) { return "/fake/agy", nil }
	agyRunUsageFunc = func(_ context.Context, path string) ([]byte, error) {
		ranWith = path
		return []byte(agyUsageSample), nil
	}
	windows, err := FetchAntigravityQuota(context.Background())
	require.NoError(t, err)
	assert.Len(t, windows, 4)
	assert.Equal(t, "/fake/agy", ranWith)

	agyRunUsageFunc = func(context.Context, string) ([]byte, error) { return nil, errors.New("boom") }
	_, err = FetchAntigravityQuota(context.Background())
	require.EqualError(t, err, "boom")
}

func TestRunAgyUsage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as agy")
	}
	dir := t.TempDir()
	write := func(name, script string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755))
		return path
	}

	// Called as `agy usage --json`
	ok := write("agy-ok", `[ "$1 $2" = "usage --json" ] || exit 9
echo '{"status":"SUCCESS"}'`)
	out, err := runAgyUsage(context.Background(), ok)
	require.NoError(t, err)
	assert.JSONEq(t, `{"status":"SUCCESS"}`, string(out))

	// A failing run that still printed its envelope is read for its status
	failedEnvelope := write("agy-envelope", `echo '{"status":"ERROR","response":"not signed in"}'; exit 1`)
	out, err = runAgyUsage(context.Background(), failedEnvelope)
	require.NoError(t, err)
	_, err = ParseAntigravityUsage(out)
	assert.ErrorIs(t, err, ErrAgyUsageUnavailable)

	failed := write("agy-fail", `echo 'unknown command' >&2; exit 2`)
	_, err = runAgyUsage(context.Background(), failed)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown command")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	slow := write("agy-slow", `sleep 10`)
	start := time.Now()
	_, err = runAgyUsage(ctx, slow)
	require.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestLookupAgyFindsTheInstallersFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix install path")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	_, err := lookupAgy()
	if err == nil {
		t.Skip("an agy is installed system-wide on this machine")
	}
	require.ErrorIs(t, err, ErrAgyNotInstalled)

	bin := filepath.Join(home, ".local", "bin")
	require.NoError(t, os.MkdirAll(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "agy"), []byte("#!/bin/sh\n"), 0o644))
	_, err = lookupAgy()
	require.ErrorIs(t, err, ErrAgyNotInstalled, "not executable")

	require.NoError(t, os.Chmod(filepath.Join(bin, "agy"), 0o755))
	path, err := lookupAgy()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(bin, "agy"), path)
}
