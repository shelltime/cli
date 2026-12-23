package model

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	DefaultCursorAPIEndpoint     = "https://api2.cursor.sh"
	cursorSafeStorageTokenPrefix = "cursor-safe-storage:v1:"
)

var (
	ErrCursorAuthMissing    = errors.New("grok build authentication not found")
	ErrCursorTokenInvalid   = errors.New("grok build auth token invalid")
	ErrCursorTokenEncrypted = errors.New("grok build auth token is encrypted in state.vscdb")
)

// CursorAuthData holds the resolved Grok Build (formerly Cursor) bearer access token and API endpoint.
type CursorAuthData struct {
	AccessToken string
	Endpoint    string
	Source      string
}

// cursorNoRedirectClient builds an HTTP client that never forwards bearer tokens across redirects.
func cursorNoRedirectClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: HTTPTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ResolveCursorAPIEndpoint returns the Grok Build / Cursor API base URL from config,
// GROK_BUILD_API_ENDPOINT, CURSOR_API_ENDPOINT, or default.
func ResolveCursorAPIEndpoint(cfg *CursorConfig) string {
	if cfg != nil {
		if ep := strings.TrimSpace(cfg.APIEndpoint); ep != "" {
			return strings.TrimRight(ep, "/")
		}
	}
	if ep := strings.TrimSpace(os.Getenv("GROK_BUILD_API_ENDPOINT")); ep != "" {
		return strings.TrimRight(ep, "/")
	}
	if ep := strings.TrimSpace(os.Getenv("CURSOR_API_ENDPOINT")); ep != "" {
		return strings.TrimRight(ep, "/")
	}
	return DefaultCursorAPIEndpoint
}

// ExchangeCursorAPIKey trades a Grok Build / Cursor user API key for the access token the RPCs accept.
func ExchangeCursorAPIKey(ctx context.Context, endpoint, apiKey string, client *http.Client) (string, error) {
	if client == nil {
		client = cursorNoRedirectClient(10 * time.Second)
	}
	ep := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if ep == "" {
		ep = DefaultCursorAPIEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/auth/exchange_user_api_key", bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "shelltime-cli")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", ErrCursorTokenInvalid
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("cursor API key exchange returned status %d", resp.StatusCode)
	}

	var parsed struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("failed to decode cursor API key exchange response: %w", err)
	}
	if strings.TrimSpace(parsed.AccessToken) == "" {
		return "", ErrCursorTokenInvalid
	}
	return strings.TrimSpace(parsed.AccessToken), nil
}

const grokCursorSessionKey = "cursor::session"

// LoadCursorAuth resolves a Grok Build / Cursor bearer access token from:
//  1. GROK_BUILD_AUTH_TOKEN or CURSOR_AUTH_TOKEN environment variable
//  2. GROK_BUILD_API_KEY or CURSOR_API_KEY environment variable (exchanged via /auth/exchange_user_api_key)
//  3. cfg.APIKey from ShellTime config (exchanged via /auth/exchange_user_api_key)
//  4. Grok Build TUI login ($GROK_AUTH_PATH, then $GROK_HOME/auth.json)
//  5. Local auth files (~/.cursor/auth.json, ~/.config/cursor/auth.json)
//  6. Local Grok Build / Cursor IDE state.vscdb (cursorAuth/accessToken)
func LoadCursorAuth(ctx context.Context, cfg *CursorConfig) (*CursorAuthData, error) {
	return loadCursorAuthWithClient(ctx, cfg, nil)
}

func loadCursorAuthWithClient(ctx context.Context, cfg *CursorConfig, client *http.Client) (*CursorAuthData, error) {
	endpoint := ResolveCursorAPIEndpoint(cfg)

	if token := strings.TrimSpace(os.Getenv("GROK_BUILD_AUTH_TOKEN")); token != "" {
		return &CursorAuthData{
			AccessToken: token,
			Endpoint:    endpoint,
			Source:      "env:GROK_BUILD_AUTH_TOKEN",
		}, nil
	}

	if token := strings.TrimSpace(os.Getenv("CURSOR_AUTH_TOKEN")); token != "" {
		return &CursorAuthData{
			AccessToken: token,
			Endpoint:    endpoint,
			Source:      "env:CURSOR_AUTH_TOKEN",
		}, nil
	}

	if apiKey := strings.TrimSpace(os.Getenv("GROK_BUILD_API_KEY")); apiKey != "" {
		token, err := ExchangeCursorAPIKey(ctx, endpoint, apiKey, client)
		if err != nil {
			return nil, err
		}
		return &CursorAuthData{
			AccessToken: token,
			Endpoint:    endpoint,
			Source:      "env:GROK_BUILD_API_KEY",
		}, nil
	}

	if apiKey := strings.TrimSpace(os.Getenv("CURSOR_API_KEY")); apiKey != "" {
		token, err := ExchangeCursorAPIKey(ctx, endpoint, apiKey, client)
		if err != nil {
			return nil, err
		}
		return &CursorAuthData{
			AccessToken: token,
			Endpoint:    endpoint,
			Source:      "env:CURSOR_API_KEY",
		}, nil
	}

	if cfg != nil && strings.TrimSpace(cfg.APIKey) != "" {
		token, err := ExchangeCursorAPIKey(ctx, endpoint, strings.TrimSpace(cfg.APIKey), client)
		if err != nil {
			return nil, err
		}
		return &CursorAuthData{
			AccessToken: token,
			Endpoint:    endpoint,
			Source:      "config:grokBuild.apiKey",
		}, nil
	}

	if token, origin, src := readGrokTUIAuth(); token != "" {
		ep := endpoint
		if origin != "" && !cursorAPIEndpointOverridden(cfg) {
			ep = origin
		}
		return &CursorAuthData{
			AccessToken: token,
			Endpoint:    ep,
			Source:      src,
		}, nil
	}

	if token, apiKey, src := readLocalCursorAuthFile(); token != "" || apiKey != "" {
		if token != "" {
			return &CursorAuthData{
				AccessToken: token,
				Endpoint:    endpoint,
				Source:      src,
			}, nil
		}
		exchanged, err := ExchangeCursorAPIKey(ctx, endpoint, apiKey, client)
		if err != nil {
			return nil, err
		}
		return &CursorAuthData{
			AccessToken: exchanged,
			Endpoint:    endpoint,
			Source:      src,
		}, nil
	}

	token, err := readCursorStateVscdbToken()
	if err != nil {
		return nil, err
	}
	if token != "" {
		return &CursorAuthData{
			AccessToken: token,
			Endpoint:    endpoint,
			Source:      "cursor:state.vscdb",
		}, nil
	}

	return nil, ErrCursorAuthMissing
}

func cursorAPIEndpointOverridden(cfg *CursorConfig) bool {
	if cfg != nil && strings.TrimSpace(cfg.APIEndpoint) != "" {
		return true
	}
	if strings.TrimSpace(os.Getenv("GROK_BUILD_API_ENDPOINT")) != "" {
		return true
	}
	return strings.TrimSpace(os.Getenv("CURSOR_API_ENDPOINT")) != ""
}

func grokAuthFilePaths() []string {
	var paths []string
	seen := map[string]struct{}{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		paths = append(paths, p)
	}
	add(os.Getenv("GROK_AUTH_PATH"))
	if home := ResolveGrokHome(); home != "" {
		add(filepath.Join(home, "auth.json"))
	}
	return paths
}

// readGrokTUIAuth reads the Grok Build TUI login written by `grok login`.
// The Cursor-account session lives under "cursor::session".key.
func readGrokTUIAuth() (accessToken, apiOrigin, source string) {
	for _, p := range grokAuthFilePaths() {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		tok, origin := parseGrokAuthJSON(data)
		if tok != "" {
			return tok, origin, "file:" + p
		}
	}
	return "", "", ""
}

func parseGrokAuthJSON(data []byte) (accessToken, apiOrigin string) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", ""
	}
	if raw, ok := doc[grokCursorSessionKey]; ok {
		var sess struct {
			Key       string `json:"key"`
			APIOrigin string `json:"api_origin"`
		}
		if err := json.Unmarshal(raw, &sess); err == nil {
			tok := strings.TrimSpace(sess.Key)
			if tok != "" && !strings.HasPrefix(tok, cursorSafeStorageTokenPrefix) {
				return tok, strings.TrimRight(strings.TrimSpace(sess.APIOrigin), "/")
			}
		}
	}
	var legacy struct {
		AccessToken string `json:"accessToken"`
		AccessSnake string `json:"access_token"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return "", ""
	}
	tok := strings.TrimSpace(legacy.AccessToken)
	if tok == "" {
		tok = strings.TrimSpace(legacy.AccessSnake)
	}
	return tok, ""
}

func readLocalCursorAuthFile() (accessToken, apiKey, source string) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", "", ""
	}
	candidates := []string{
		filepath.Join(home, ".cursor", "auth.json"),
		filepath.Join(home, ".config", "cursor", "auth.json"),
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var doc struct {
			AccessToken string `json:"accessToken"`
			AccessSnake string `json:"access_token"`
			APIKey      string `json:"apiKey"`
			APIKeySnake string `json:"api_key"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			continue
		}
		tok := strings.TrimSpace(doc.AccessToken)
		if tok == "" {
			tok = strings.TrimSpace(doc.AccessSnake)
		}
		key := strings.TrimSpace(doc.APIKey)
		if key == "" {
			key = strings.TrimSpace(doc.APIKeySnake)
		}
		if tok != "" || key != "" {
			return tok, key, "file:" + p
		}
	}
	return "", "", ""
}

func cursorStateVscdbPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		return []string{
			filepath.Join(home, "Library", "Application Support", "Grok Build", "User", "globalStorage", "state.vscdb"),
			filepath.Join(home, "Library", "Application Support", "Cursor", "User", "globalStorage", "state.vscdb"),
		}
	case "linux":
		xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
		if xdg == "" {
			xdg = filepath.Join(home, ".config")
		}
		return []string{
			filepath.Join(xdg, "Grok Build", "User", "globalStorage", "state.vscdb"),
			filepath.Join(xdg, "Cursor", "User", "globalStorage", "state.vscdb"),
		}
	default:
		return nil
	}
}

func readCursorStateVscdbToken() (string, error) {
	var sawEncrypted bool
	for _, p := range cursorStateVscdbPaths() {
		tok := readAccessTokenFromVscdb(p)
		if tok == "" {
			continue
		}
		if strings.HasPrefix(tok, cursorSafeStorageTokenPrefix) {
			sawEncrypted = true
			continue
		}
		return tok, nil
	}
	if sawEncrypted {
		return "", ErrCursorTokenEncrypted
	}
	return "", nil
}

func readAccessTokenFromVscdb(dbPath string) string {
	if _, err := os.Stat(dbPath); err != nil {
		return ""
	}
	dsn := (&url.URL{
		Scheme:   "file",
		Path:     dbPath,
		RawQuery: "mode=ro&_pragma=busy_timeout(100)&_pragma=query_only(ON)",
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return ""
	}
	defer db.Close()

	var raw string
	err = db.QueryRow("SELECT value FROM ItemTable WHERE key = 'cursorAuth/accessToken'").Scan(&raw)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(raw)
}
