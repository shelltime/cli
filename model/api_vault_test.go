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
			_, _ = io.WriteString(w, `{"name":"APNS_KEY","kind":"file","fileName":"AuthKey.p8","contentType":"application/pkcs8","size":5,"value":"hello","masked":false}`)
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

	res, err = SetVaultItem(ctx, ep, "APNS_KEY", VaultSetRequest{File: &VaultFileUpload{Name: "AuthKey.p8", Content: "hello"}})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"file": map[string]any{"name": "AuthKey.p8", "content": "hello"}}, gotBody, "the contents as text; no content type: the server guesses it")

	file, err := GetVaultItem(ctx, ep, "APNS_KEY", true)
	require.NoError(t, err)
	assert.True(t, file.IsFile())
	assert.Equal(t, "hello", file.Value, "a file's contents come in value")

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

func TestIsVaultText(t *testing.T) {
	for name, content := range map[string]string{
		"a .p8 key":     "-----BEGIN PRIVATE KEY-----\nMIGT\n-----END PRIVATE KEY-----\n",
		"tabs and CRLF": "A=1\tx\r\nB=2\r\n",
		"any script":    "\ufeffキー=値 🔑",
	} {
		assert.True(t, IsVaultText([]byte(content)), name)
	}
	for name, content := range map[string][]byte{
		"a .p12":        {0x30, 0x82, 0x0a, 0x00, 0xff},
		"invalid UTF-8": []byte("key\xff"),
		"a NUL":         []byte("a\x00b"),
		"an escape":     []byte("\x1b[31m"),
		"DEL":           []byte("a\x7f"),
		"a C1 control":  []byte("a\u0085b"),
	} {
		assert.False(t, IsVaultText(content), name)
	}
}

func TestVaultFileIsBinary(t *testing.T) {
	for _, name := range []string{"dist.p12", "Dist.P12", "/certs/sign.pfx", "a.b.PFX"} {
		assert.True(t, VaultFileIsBinary(name), name)
	}
	for _, name := range []string{"AuthKey.p8", "p12", "cert.pem", "release.jks", "dist.p12.txt", ""} {
		assert.False(t, VaultFileIsBinary(name), name)
	}
}

func TestVaultItemBytes(t *testing.T) {
	p12 := VaultItemWithValue{VaultItem: VaultItem{Name: "C", Kind: VaultKindFile, Encoding: VaultEncodingBase64}, Value: "MIIKAP/+"}
	b, err := p12.Bytes()
	assert.NoError(t, err)
	assert.Equal(t, []byte{0x30, 0x82, 0x0a, 0x00, 0xff, 0xfe}, b)

	text := VaultItemWithValue{VaultItem: VaultItem{Name: "K", Kind: VaultKindFile, Encoding: "text"}, Value: "MIIKAP/+"}
	b, err = text.Bytes()
	assert.NoError(t, err)
	assert.Equal(t, []byte("MIIKAP/+"), b, "a text file as it is")

	broken := VaultItemWithValue{VaultItem: VaultItem{Name: "C", Kind: VaultKindFile, Encoding: VaultEncodingBase64}, Value: "not base64!"}
	_, err = broken.Bytes()
	assert.Error(t, err)
}
