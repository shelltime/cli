package model

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewHTTPStatusError(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantMsg    string
		wantScope  string
		wantDenied bool
	}{
		{name: "REST error", status: 400, body: `{"code":400,"error":"bad batch"}`, wantMsg: "bad batch"},
		{name: "no message", status: 502, body: `{}`, wantMsg: "HTTP error: 502"},
		{name: "not JSON", status: 502, body: `<html>`, wantMsg: "HTTP error: 502"},
		{
			name: "REST scope refusal", status: 403, wantDenied: true, wantScope: "vault:read", wantMsg: "the vault:read permission",
			body: `{"code":403,"error":"no","reason":"insufficient_scope","scope":"vault:read"}`,
		},
		{
			name: "GraphQL scope refusal", status: 403, wantDenied: true, wantScope: "dotfiles:read", wantMsg: "the dotfiles:read permission",
			body: `{"data":null,"errors":[{"message":"[403]: no","extensions":{"code":403,"message":"no","reason":"insufficient_scope","scope":"dotfiles:read"}}]}`,
		},
		{
			// Not open to any scoped token, so there is no permission to name
			name: "refusal without a scope", status: 403, wantDenied: true, wantMsg: "sign in on the web",
			body: `{"code":403,"error":"sign in on the web","reason":"insufficient_scope"}`,
		},
		{name: "another 403", status: 403, body: `{"code":403,"error":"not yours"}`, wantMsg: "not yours"},
		{name: "GraphQL error without extensions", status: 404, body: `{"errors":[{"message":"[404]: gone"}]}`, wantMsg: "[404]: gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newHTTPStatusError(tt.status, []byte(tt.body))
			assert.Equal(t, tt.status, err.StatusCode)
			assert.Contains(t, err.Error(), tt.wantMsg)
			assert.Equal(t, tt.wantScope, err.Scope)
			assert.Equal(t, tt.wantDenied, IsInsufficientScope(err))
		})
	}
}

// With several endpoints the data is only finished with once every one of them refuses it for
// the token's permissions.
func TestIsInsufficientScope_SeveralEndpoints(t *testing.T) {
	refused := &HTTPStatusError{StatusCode: http.StatusForbidden, Reason: reasonInsufficientScope}
	down := &HTTPStatusError{StatusCode: http.StatusBadGateway}

	assert.False(t, IsInsufficientScope(nil))
	assert.True(t, IsInsufficientScope(errors.Join(refused, refused)))
	assert.False(t, IsInsufficientScope(errors.Join(refused, down)))
	assert.False(t, IsInsufficientScope(errors.Join(down, refused)))
}

func TestTokenInfo_MissingCLIScopes(t *testing.T) {
	assert.Empty(t, TokenInfo{FullAccess: true}.MissingCLIScopes())
	assert.Empty(t, TokenInfo{Scopes: CLITokenScopes}.MissingCLIScopes())
	assert.Equal(t, CLITokenScopes, TokenInfo{}.MissingCLIScopes())

	missing := TokenInfo{Scopes: []string{"agents:write", "account:read"}}.MissingCLIScopes()
	assert.NotContains(t, missing, "agents:write")
	assert.Contains(t, missing, "agents:read", "write doesn't include read")
	assert.Len(t, missing, len(CLITokenScopes)-1)
}

func TestFetchTokenInfo(t *testing.T) {
	status, body := http.StatusOK, `{"id":7,"name":"cloud","scopes":["agents:write"],"fullAccess":false,"expireAt":null}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/token", r.URL.Path)
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "CLI tok", r.Header.Get("Authorization"))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	endpoint := Endpoint{Token: "tok", APIEndpoint: srv.URL}

	info, err := FetchTokenInfo(context.Background(), endpoint)
	require.NoError(t, err)
	assert.Equal(t, TokenInfo{ID: 7, Scopes: []string{"agents:write"}}, info)

	// A server from before permissions
	status, body = http.StatusNotFound, "404 page not found"
	_, err = FetchTokenInfo(context.Background(), endpoint)
	var statusErr *HTTPStatusError
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, http.StatusNotFound, statusErr.StatusCode)
}
