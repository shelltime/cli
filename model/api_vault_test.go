package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVaultAPI(t *testing.T) {
	var gotPath, gotQuery, gotMethod, gotAuth string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotMethod, gotAuth = r.URL.Path, r.URL.RawQuery, r.Method, r.Header.Get("Authorization")
		gotBody = nil
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &gotBody)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/vault":
			_, _ = io.WriteString(w, `{"items":[{"name":"API_KEY","tags":["ai"],"maskedValue":"sk-1********cdef","updatedAt":"2026-12-09T10:00:00Z"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/vault/MISSING":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":404,"error":"No vault item has that name"}`)
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"name":"API_KEY","value":"sk-123456789abcdef","masked":false}`)
		case r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"item":{"name":"API_KEY","maskedValue":"sk-1********cdef"},"created":true}`)
		}
	}))
	t.Cleanup(server.Close)
	ep := Endpoint{APIEndpoint: server.URL, Token: "tok"}
	ctx := context.Background()

	items, err := ListVault(ctx, ep, " api ", []string{"ai", "prod"})
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/vault", gotPath)
	assert.Equal(t, "q=api&tags=ai%2Cprod", gotQuery)
	assert.Equal(t, "CLI tok", gotAuth)
	require.Len(t, items, 1)
	assert.Equal(t, "sk-1********cdef", items[0].MaskedValue)
	assert.Equal(t, 2026, items[0].UpdatedAt.Year())

	_, err = ListVault(ctx, ep, "", nil)
	require.NoError(t, err)
	assert.Empty(t, gotQuery)

	item, err := GetVaultItem(ctx, ep, "API_KEY", true)
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/vault/API_KEY", gotPath)
	assert.Equal(t, "full=true", gotQuery)
	assert.Equal(t, "sk-123456789abcdef", item.Value)
	assert.False(t, item.Masked)

	_, err = GetVaultItem(ctx, ep, "MISSING", false)
	require.Error(t, err)
	assert.Equal(t, "No vault item has that name", err.Error())
	var statusErr *HTTPStatusError
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, http.StatusNotFound, statusErr.StatusCode)

	v, tags := "secret", []string{}
	res, err := SetVaultItem(ctx, ep, "API_KEY", VaultSetRequest{Value: &v, Tags: &tags})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPut, gotMethod)
	assert.Equal(t, map[string]any{"value": "secret", "tags": []any{}}, gotBody, "an empty tags list clears them; a missing description keeps it")
	assert.True(t, res.Created)
}
