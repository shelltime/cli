package model

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlushIntervalDuration(t *testing.T) {
	cases := []struct {
		name    string
		seconds int
		want    time.Duration
	}{
		{"unset is the default", 0, DefaultFlushInterval},
		{"negative turns it off", -1, 0},
		{"taken as seconds", 120, 2 * time.Minute},
		{"raised to the minimum", 1, minFlushInterval},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ShellTimeConfig{FlushInterval: tc.seconds}.FlushIntervalDuration())
		})
	}
}

func TestShouldFlush(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	rows := func(n int) []TrackingData { return make([]TrackingData, n) }
	cfg := ShellTimeConfig{FlushCount: 10}

	cases := []struct {
		name   string
		result TrackingBuildResult
		cfg    ShellTimeConfig
		want   bool
	}{
		{"nothing pending", TrackingBuildResult{NoCursorExist: true}, cfg, false},
		{"first batch goes at once", TrackingBuildResult{Data: rows(1), NoCursorExist: true, OldestRecordingTime: now}, cfg, true},
		{"flushCount reached", TrackingBuildResult{Data: rows(10), OldestRecordingTime: now}, cfg, true},
		{"few and recent wait", TrackingBuildResult{Data: rows(3), OldestRecordingTime: now.Add(-10 * time.Second)}, cfg, false},
		{"few but the oldest waited the interval", TrackingBuildResult{Data: rows(3), OldestRecordingTime: now.Add(-DefaultFlushInterval)}, cfg, true},
		{"no time limit when turned off", TrackingBuildResult{Data: rows(3), OldestRecordingTime: now.Add(-time.Hour)}, ShellTimeConfig{FlushCount: 10, FlushInterval: -1}, false},
		{"a longer interval waits longer", TrackingBuildResult{Data: rows(3), OldestRecordingTime: now.Add(-time.Minute)}, ShellTimeConfig{FlushCount: 10, FlushInterval: 300}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.result.ShouldFlush(tc.cfg, now))
		})
	}
}

func TestFlushDueIn(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cfg := ShellTimeConfig{FlushCount: 10}
	pending := TrackingBuildResult{Data: make([]TrackingData, 2), OldestRecordingTime: now.Add(-10 * time.Second)}

	assert.Equal(t, DefaultFlushInterval-10*time.Second, pending.FlushDueIn(cfg, now))
	assert.Equal(t, time.Duration(0), pending.FlushDueIn(cfg, now.Add(time.Hour)), "overdue is due now")
	assert.Equal(t, time.Duration(-1), pending.FlushDueIn(ShellTimeConfig{FlushInterval: -1}, now), "no time limit")
	assert.Equal(t, time.Duration(-1), TrackingBuildResult{}.FlushDueIn(cfg, now), "nothing pending")
}

// The flush interval is measured from the longest waiting command, not the newest one.
func TestBuildTrackingData_OldestRecordingTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store := newFileStore()

	first := savePair(t, store, "git status", 0)
	savePair(t, store, "make build", time.Minute)
	last := savePair(t, store, "go test ./...", 2*time.Minute)

	res, err := BuildTrackingData(context.Background(), store, ShellTimeConfig{})
	require.NoError(t, err)
	require.Len(t, res.Data, 3)
	assert.Equal(t, first.UnixNano(), res.OldestRecordingTime.UnixNano())
	assert.Equal(t, last.UnixNano(), res.LatestRecordingTime.UnixNano())

	// After a sync the oldest is the first command the cursor didn't cover
	require.NoError(t, store.SetCursor(context.Background(), first))
	res, err = BuildTrackingData(context.Background(), store, ShellTimeConfig{})
	require.NoError(t, err)
	require.Len(t, res.Data, 2)
	assert.Equal(t, first.Add(time.Minute).UnixNano(), res.OldestRecordingTime.UnixNano())
}

func TestMergeConfig_FlushInterval(t *testing.T) {
	base := ShellTimeConfig{FlushInterval: 60}
	mergeConfig(&base, &ShellTimeConfig{})
	assert.Equal(t, 60, base.FlushInterval, "an unset local value keeps the base one")

	mergeConfig(&base, &ShellTimeConfig{FlushInterval: -1})
	assert.Equal(t, -1, base.FlushInterval, "a local file can turn the time limit off")
}
