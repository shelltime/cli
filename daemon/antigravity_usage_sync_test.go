package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
)

func TestAntigravityUsageSyncService_SkipsUnchangedDBs(t *testing.T) {
	origList := listProcessNamesFunc
	origRoots := antigravityDataRootsFunc
	origCollect := collectAntigravityDBFilesFunc
	origParse := parseAntigravityDBFilesFunc
	origFP := antigravityDBFingerprintFunc
	t.Cleanup(func() {
		listProcessNamesFunc = origList
		antigravityDataRootsFunc = origRoots
		collectAntigravityDBFilesFunc = origCollect
		parseAntigravityDBFilesFunc = origParse
		antigravityDBFingerprintFunc = origFP
	})

	var backfillHits, completeHits, parseCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/cc/backfill/sessions":
			_ = json.NewEncoder(w).Encode(model.AICodeBackfillSessionsResponse{})
		case "/api/v1/cc/backfill":
			backfillHits.Add(1)
			_ = json.NewEncoder(w).Encode(model.AICodeBackfillResponse{Success: true, Accepted: 1, Summarized: 1})
		case "/api/v1/cc/backfill/complete":
			completeHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]bool{"success": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	listProcessNamesFunc = func() ([]string, error) { return []string{"/usr/local/bin/agy"}, nil }
	antigravityDataRootsFunc = func() []string { return []string{"/fake/agy"} }
	collectAntigravityDBFilesFunc = func([]string, time.Time) ([]string, error) {
		return []string{"/fake/agy/sess-1.db"}, nil
	}
	fp := "100:1/-"
	antigravityDBFingerprintFunc = func(string) (string, time.Time, error) {
		return fp, time.Now(), nil
	}
	now := time.Now().Add(-time.Hour).UTC()
	inTok := 200
	parseAntigravityDBFilesFunc = func([]string, model.BackfillOptions) (*model.BackfillParseResult, error) {
		parseCalls.Add(1)
		return &model.BackfillParseResult{
			Sessions: []*model.BackfillSession{{
				ID:         "sess-1",
				ClientType: model.AICodeClientAntigravity,
				Start:      now,
				End:        now,
				Events: []model.AICodeBackfillEvent{{
					EventID:     "bf1:fedcba9876543210fedcba9876543210fedcba98",
					EventType:   model.AICodeEventApiRequest,
					ClientType:  model.AICodeClientAntigravity,
					Timestamp:   now.Unix(),
					SessionID:   "sess-1",
					Model:       "gemini-3.1-pro",
					InputTokens: &inTok,
				}},
			}},
		}, nil
	}

	svc := NewAntigravityUsageSyncService(model.ShellTimeConfig{
		Token:       "st_test",
		APIEndpoint: srv.URL,
	})

	// First tick parses and uploads.
	svc.sync(context.Background())
	assert.Equal(t, int32(1), parseCalls.Load())
	assert.Equal(t, int32(1), backfillHits.Load())
	assert.Equal(t, int32(1), completeHits.Load())

	// Second tick with unchanged fingerprint skips parsing entirely.
	svc.sync(context.Background())
	assert.Equal(t, int32(1), parseCalls.Load())

	// Third tick with updated WAL fingerprint re-parses and uploads.
	fp = "100:1/50:2"
	svc.sync(context.Background())
	assert.Equal(t, int32(2), parseCalls.Load())
	assert.Equal(t, int32(2), backfillHits.Load())
}

func TestAntigravityUsageSyncService_SendsQuotaFromAgyUsage(t *testing.T) {
	origList := listProcessNamesFunc
	origRoots := antigravityDataRootsFunc
	origCollect := collectAntigravityDBFilesFunc
	origQuota := fetchAntigravityQuotaFunc
	t.Cleanup(func() {
		listProcessNamesFunc = origList
		antigravityDataRootsFunc = origRoots
		collectAntigravityDBFilesFunc = origCollect
		fetchAntigravityQuotaFunc = origQuota
	})

	type window struct {
		LimitID               string  `json:"limit_id"`
		LimitName             string  `json:"limit_name"`
		GroupName             string  `json:"group_name"`
		GroupDescription      string  `json:"group_description"`
		UsagePercentage       float64 `json:"usage_percentage"`
		ResetsAt              string  `json:"resets_at"`
		WindowDurationMinutes int     `json:"window_duration_minutes"`
	}
	var got struct {
		SchemaVersion int      `json:"schema_version"`
		Windows       []window `json:"windows"`
	}
	var quotaHits atomic.Int32
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/antigravity-usage" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		quotaHits.Add(1)
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	running := true
	listProcessNamesFunc = func() ([]string, error) {
		if running {
			return []string{"/Applications/Antigravity.app/Contents/MacOS/Antigravity"}, nil
		}
		return []string{"zsh"}, nil
	}
	antigravityDataRootsFunc = func() []string { return nil }
	collectAntigravityDBFilesFunc = func([]string, time.Time) ([]string, error) { return nil, nil }

	var quotaCalls atomic.Int32
	reset := time.Date(2026, 12, 8, 15, 18, 15, 0, time.UTC)
	fetchAntigravityQuotaFunc = func(context.Context) ([]model.AntigravityQuotaWindow, error) {
		quotaCalls.Add(1)
		return []model.AntigravityQuotaWindow{
			{LimitID: "gemini-weekly", LimitName: "Weekly Limit Remaining", GroupName: "Gemini Models", GroupDescription: "Models within this group: Gemini 4 Neon", RemainingFraction: 0.75, ResetAt: reset, WindowDurationMinutes: 10080},
			{LimitID: "3p-5h", LimitName: "Five Hour Limit Remaining", GroupName: "Claude and GPT models", RemainingFraction: 1, WindowDurationMinutes: 300},
		}, nil
	}

	svc := NewAntigravityUsageSyncService(model.ShellTimeConfig{Token: "st_test", APIEndpoint: srv.URL})
	svc.sync(context.Background())

	assert.Equal(t, int32(1), quotaHits.Load())
	assert.Equal(t, "CLI st_test", auth)
	assert.Equal(t, 1, got.SchemaVersion)
	if assert.Len(t, got.Windows, 2) {
		assert.Equal(t, window{
			LimitID: "gemini-weekly", LimitName: "Weekly Limit Remaining", GroupName: "Gemini Models",
			GroupDescription: "Models within this group: Gemini 4 Neon", UsagePercentage: 25,
			ResetsAt: "2026-12-08T15:18:15Z", WindowDurationMinutes: 10080,
		}, got.Windows[0])
		assert.Equal(t, "", got.Windows[1].ResetsAt, "a window that has not started has no reset time")
		assert.Zero(t, got.Windows[1].UsagePercentage)
	}

	// Without Antigravity running, agy is not asked.
	running = false
	svc.sync(context.Background())
	assert.Equal(t, int32(1), quotaCalls.Load())

	// agy missing is skipped quietly and nothing is sent.
	running = true
	fetchAntigravityQuotaFunc = func(context.Context) ([]model.AntigravityQuotaWindow, error) {
		return nil, model.ErrAgyNotInstalled
	}
	svc.sync(context.Background())
	assert.Equal(t, int32(1), quotaHits.Load())
}
