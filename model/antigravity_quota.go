package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// AntigravityQuotaWindow is one quota window of Google Antigravity, read from
// `agy usage --json`: a bucket of a model group, such as Gemini Models' 5-hour limit.
type AntigravityQuotaWindow struct {
	// LimitID is Antigravity's bucket id, e.g. "gemini-5h" or "3p-weekly".
	LimitID string
	// LimitName is Antigravity's bucket name, e.g. "Five Hour Limit Remaining".
	LimitName string
	// GroupName is the model group sharing the window, e.g. "Gemini Models".
	GroupName string
	// GroupDescription lists the group's models, as Antigravity words it.
	GroupDescription string
	// Window is Antigravity's window name: "5h", "weekly", ...
	Window string
	// RemainingFraction is the share of the window left, 0 to 1.
	RemainingFraction float64
	// ResetAt is when the window is full again; zero while it has not started
	// (Antigravity reports the Unix epoch then, and the window is full).
	ResetAt time.Time
	// WindowDurationMinutes is the window's length (300 for "5h", 10080 for
	// "weekly"), 0 when Antigravity names a length this doesn't know.
	WindowDurationMinutes int
}

// UsagePercentage is the share of the window used, 0 to 100.
func (w AntigravityQuotaWindow) UsagePercentage() float64 {
	used := (1 - w.RemainingFraction) * 100
	return math.Min(100, math.Max(0, used))
}

var (
	// ErrAgyNotInstalled means no `agy` binary was found: the Antigravity CLI
	// (https://antigravity.google/docs/cli/install) is not installed, or not
	// where the daemon looks.
	ErrAgyNotInstalled = errors.New("agy (Antigravity CLI) not installed")
	// ErrAgyUsageUnavailable means `agy usage --json` ran but gave no quota.
	ErrAgyUsageUnavailable = errors.New("agy usage reported no quota")
)

// AntigravityQuotaSkipReason names an expected reason a quota reading can't be
// taken (agy missing, signed out), which the daemon logs quietly.
func AntigravityQuotaSkipReason(err error) (string, bool) {
	switch {
	case errors.Is(err, ErrAgyNotInstalled):
		return "agy_not_installed", true
	case errors.Is(err, ErrAgyUsageUnavailable):
		return "agy_usage_unavailable", true
	}
	return "", false
}

// agyUsageTimeout bounds one `agy usage --json` run: it asks Google's servers.
const agyUsageTimeout = 20 * time.Second

// agyEpochFloor: a reset time this early is Antigravity's "not started", not a date.
var agyEpochFloor = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// agyLookPathFunc finds the agy binary. It is a var so tests can stub it.
var agyLookPathFunc = lookupAgy

// agyRunUsageFunc runs `agy usage --json` and returns its stdout. It is a var so
// tests never start a real agy.
var agyRunUsageFunc = runAgyUsage

// AntigravityCLISearchPaths are the places the daemon looks for agy beyond PATH:
// the official installer puts it in ~/.local/bin, which a daemon's PATH lacks.
func AntigravityCLISearchPaths() []string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		var paths []string
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			paths = append(paths, filepath.Join(local, "agy", "bin", "agy.exe"))
		}
		return paths
	}
	paths := []string{}
	if home != "" {
		paths = append(paths, filepath.Join(home, ".local", "bin", "agy"))
	}
	return append(paths, "/opt/homebrew/bin/agy", "/usr/local/bin/agy")
}

func lookupAgy() (string, error) {
	if path, err := exec.LookPath("agy"); err == nil {
		return path, nil
	}
	for _, path := range AntigravityCLISearchPaths() {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			continue
		}
		return path, nil
	}
	return "", ErrAgyNotInstalled
}

func runAgyUsage(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, agyUsageTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, "usage", "--json")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// A child that agy leaves holding the pipes must not keep the daemon waiting.
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("agy usage --json: %w", ctx.Err())
	}
	if err != nil {
		// agy may still have printed its JSON envelope with a failure status.
		if stdout.Len() > 0 {
			return stdout.Bytes(), nil
		}
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg != "" {
			return nil, fmt.Errorf("agy usage --json: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("agy usage --json: %w", err)
	}
	return stdout.Bytes(), nil
}

// FetchAntigravityQuota runs `agy usage --json` and returns Antigravity's quota windows.
func FetchAntigravityQuota(ctx context.Context) ([]AntigravityQuotaWindow, error) {
	path, err := agyLookPathFunc()
	if err != nil {
		return nil, err
	}
	out, err := agyRunUsageFunc(ctx, path)
	if err != nil {
		return nil, err
	}
	return ParseAntigravityUsage(out)
}

type agyUsageEnvelope struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Command  *struct {
		Name string `json:"name"`
		Data *struct {
			Groups []agyUsageGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type agyUsageGroup struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Buckets     []agyUsageBucket `json:"buckets"`
}

type agyUsageBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

// ParseAntigravityUsage reads the output of `agy usage --json`: a JSON envelope
// whose command.data.groups hold the model groups and their quota buckets. Text
// agy prints before the envelope (an update notice) is skipped.
func ParseAntigravityUsage(raw []byte) ([]AntigravityQuotaWindow, error) {
	start := bytes.IndexByte(raw, '{')
	if start < 0 {
		return nil, fmt.Errorf("%w: no JSON in agy output", ErrAgyUsageUnavailable)
	}
	var env agyUsageEnvelope
	if err := json.NewDecoder(bytes.NewReader(raw[start:])).Decode(&env); err != nil {
		return nil, fmt.Errorf("parse agy usage output: %w", err)
	}
	if status := strings.TrimSpace(env.Status); status != "" && !strings.EqualFold(status, "SUCCESS") {
		detail := strings.TrimSpace(env.Response)
		if len(detail) > 200 {
			detail = detail[:200]
		}
		return nil, fmt.Errorf("%w: status %s: %s", ErrAgyUsageUnavailable, status, detail)
	}
	if env.Command == nil || env.Command.Data == nil {
		return nil, fmt.Errorf("%w: no usage data", ErrAgyUsageUnavailable)
	}

	var windows []AntigravityQuotaWindow
	seen := map[string]bool{}
	for _, g := range env.Command.Data.Groups {
		for _, b := range g.Buckets {
			id := strings.TrimSpace(b.ID)
			if id == "" || b.RemainingFraction == nil || seen[id] {
				continue
			}
			remaining := *b.RemainingFraction
			if math.IsNaN(remaining) || math.IsInf(remaining, 0) {
				continue
			}
			seen[id] = true
			w := AntigravityQuotaWindow{
				LimitID:               id,
				LimitName:             strings.TrimSpace(b.Name),
				GroupName:             strings.TrimSpace(g.Name),
				GroupDescription:      strings.TrimSpace(g.Description),
				Window:                strings.TrimSpace(b.Window),
				RemainingFraction:     math.Min(1, math.Max(0, remaining)),
				WindowDurationMinutes: agyWindowMinutes(b.Window),
			}
			if t, err := time.Parse(time.RFC3339, strings.TrimSpace(b.ResetTime)); err == nil && !t.Before(agyEpochFloor) {
				w.ResetAt = t.UTC()
			}
			windows = append(windows, w)
		}
	}
	if len(windows) == 0 {
		return nil, fmt.Errorf("%w: no quota buckets", ErrAgyUsageUnavailable)
	}
	return windows, nil
}

var agyWindowRe = regexp.MustCompile(`^(\d+)\s*(m|min|h|hr|hour|d|day|w|wk|week)s?$`)

// agyWindowMinutes turns Antigravity's window name ("5h", "weekly") into minutes.
func agyWindowMinutes(window string) int {
	w := strings.ToLower(strings.TrimSpace(window))
	switch w {
	case "hourly":
		return 60
	case "daily":
		return 24 * 60
	case "weekly":
		return 7 * 24 * 60
	}
	m := agyWindowRe.FindStringSubmatch(w)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	switch m[2] {
	case "m", "min":
		return n
	case "h", "hr", "hour":
		return n * 60
	case "d", "day":
		return n * 24 * 60
	default:
		return n * 7 * 24 * 60
	}
}
