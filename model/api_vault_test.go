package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVaultAPI(t *testing.T) {
	var gotPath, gotQuery, gotMethod, gotAuth, gotClient, gotCaller string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotMethod, gotAuth = r.URL.Path, r.URL.RawQuery, r.Method, r.Header.Get("Authorization")
		gotClient, gotCaller = r.Header.Get(VaultClientHeader), r.Header.Get(VaultCallerHeader)
		gotBody = nil
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &gotBody)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/vault":
			_, _ = io.WriteString(w, `{"items":[{"name":"API_KEY","tags":["ai"],"maskedValue":"sk-1********cdef","updatedAt":"2026-12-09T10:00:00Z"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/vault-access":
			_, _ = io.WriteString(w, `{"items":[{"id":9,"itemName":"API_KEY","action":"reveal","outcome":"ok","channel":"cli","agent":"codex","extra":{"terminal":"tmux"},"createdAt":"2026-12-09T10:00:00Z"}],"hasMore":true,"nextBefore":9}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/vault/APNS_KEY":
			_, _ = io.WriteString(w, `{"name":"APNS_KEY","kind":"file","fileName":"AuthKey.p8","contentType":"application/pkcs8","size":5,"value":"","masked":false,"contentBase64":"aGVsbG8="}`)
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
	assert.True(t, strings.HasPrefix(gotClient, "cli/"), "every vault request names the client")
	assert.NotEmpty(t, gotCaller, "and says where it runs")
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

	res, err = SetVaultItem(ctx, ep, "APNS_KEY", VaultSetRequest{File: NewVaultFileUpload("AuthKey.p8", "", []byte("hello"))})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"file": map[string]any{"name": "AuthKey.p8", "contentBase64": "aGVsbG8="}}, gotBody, "no content type: the server guesses it")

	file, err := GetVaultItem(ctx, ep, "APNS_KEY", true)
	require.NoError(t, err)
	assert.True(t, file.IsFile())
	content, err := file.Content()
	require.NoError(t, err)
	assert.Equal(t, "hello", string(content))
	text, err := (VaultItemWithValue{Value: "v"}).Content()
	require.NoError(t, err)
	assert.Equal(t, "v", string(text), "a value's content is the value")
	_, err = (VaultItemWithValue{ContentBase64: "%%"}).Content()
	assert.Error(t, err)

	page, err := ListVaultAccess(ctx, ep, VaultAccessQuery{Name: "API_KEY", Actions: []string{"reveal", "download"}, Limit: 5, Before: 99})
	require.NoError(t, err)
	assert.Equal(t, "/api/v1/vault-access", gotPath)
	assert.Equal(t, "actions=reveal%2Cdownload&before=99&limit=5&name=API_KEY", gotQuery)
	require.Len(t, page.Items, 1)
	assert.Equal(t, "codex", page.Items[0].Agent)
	assert.Equal(t, "tmux", page.Items[0].Extra["terminal"])
	assert.True(t, page.HasMore)
	require.NotNil(t, page.NextBefore)
	assert.Equal(t, 9, *page.NextBefore)
	_, err = ListVaultAccess(ctx, ep, VaultAccessQuery{})
	require.NoError(t, err)
	assert.Empty(t, gotQuery)
}
