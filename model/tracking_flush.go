package model

import "time"

const (
	// DefaultFlushInterval is how long a command waits for FlushCount others before it
	// is synced anyway, so a quiet terminal's commands reach the server within a minute.
	DefaultFlushInterval = 30 * time.Second
	// minFlushInterval keeps a small flushInterval from sending every few commands.
	minFlushInterval = 5 * time.Second
)

// FlushIntervalDuration is how long a pending command waits before it is synced
// whatever FlushCount says: DefaultFlushInterval when flushInterval is unset, at least
// minFlushInterval, and 0 (no time limit, FlushCount alone) when it is negative.
func (c ShellTimeConfig) FlushIntervalDuration() time.Duration {
	switch {
	case c.FlushInterval < 0:
		return 0
	case c.FlushInterval == 0:
		return DefaultFlushInterval
	}
	d := time.Duration(c.FlushInterval) * time.Second
	if d < minFlushInterval {
		return minFlushInterval
	}
	return d
}

// ShouldFlush says whether the pending commands go to the server now: the first batch
// (no cursor yet, so a new user sees their first command at once), FlushCount of them,
// or the oldest of them having waited FlushIntervalDuration.
func (r TrackingBuildResult) ShouldFlush(config ShellTimeConfig, now time.Time) bool {
	if len(r.Data) == 0 {
		return false
	}
	if r.NoCursorExist || len(r.Data) >= config.FlushCount {
		return true
	}
	return r.FlushDueIn(config, now) == 0
}

// FlushDueIn is how long until the oldest pending command has waited the flush
// interval: 0 once it has, and -1 when nothing waits for a time limit (no data, or
// a negative flushInterval).
func (r TrackingBuildResult) FlushDueIn(config ShellTimeConfig, now time.Time) time.Duration {
	interval := config.FlushIntervalDuration()
	if interval <= 0 || len(r.Data) == 0 || r.OldestRecordingTime.IsZero() {
		return -1
	}
	if left := interval - now.Sub(r.OldestRecordingTime); left > 0 {
		return left
	}
	return 0
}
