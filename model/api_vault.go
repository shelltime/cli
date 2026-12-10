package model

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The vault's REST API on the server (`/api/v1/vault`, docs/vault-api-spec.md
// in the server repository): list, read and save secrets by name, and read
// the access log. There is no delete: the web and the apps delete. Every
// request carries the vault's client headers (VaultRequestHeaders), which the
// server records with each read and change.

const (
	VaultKindText = "text"
	VaultKindFile = "file"
	// VaultEncodingBase64 marks a binary file (.p12, .pfx), whose contents
	// travel as base64
	VaultEncodingBase64 = "base64"

	// VaultValueMaxBytes is the longest text value the server keeps.
	VaultValueMaxBytes = 32 * 1024
	// VaultFileMaxBytes is the largest file the server keeps.
	VaultFileMaxBytes = 256 * 1024
)

// VaultItem is one of the user's vault items as the server sends it.
type VaultItem struct {
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	FileName    string    `json:"fileName,omitempty"`
	ContentType string    `json:"contentType,omitempty"`
	Encoding    string    `json:"encoding,omitempty"`
	Size        int       `json:"size"`
	Description string    `json:"description"`
	Tags        []string  `json:"tags"`
	MaskedValue string    `json:"maskedValue"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// IsFile reports whether the item holds a file.
func (i VaultItem) IsFile() bool {
	return i.Kind == VaultKindFile
}

// IsBinary reports whether the item is a binary file (a .p12 or .pfx), whose
// contents travel as base64.
func (i VaultItem) IsBinary() bool {
	return i.IsFile() && i.Encoding == VaultEncodingBase64
}

// VaultItemWithValue is a read item: Value is the full value, or a file's
// contents (a binary file's base64), when Masked is false, else the masked
// one.
type VaultItemWithValue struct {
	VaultItem
	Value  string `json:"value"`
	Masked bool   `json:"masked"`
}

// Bytes is the item as a file: the text, or a binary file's decoded bytes.
func (i VaultItemWithValue) Bytes() ([]byte, error) {
	if i.IsBinary() {
		b, err := base64.StdEncoding.DecodeString(i.Value)
		if err != nil {
			return nil, fmt.Errorf("the server sent %s's contents in a form this CLI can't read: %w", i.Name, err)
		}
		return b, nil
	}
	return []byte(i.Value), nil
}

// VaultFileIsBinary reports whether a file of that name is kept as binary: a
// .p12 or a .pfx (PKCS#12), in any case. Its contents travel as base64; every
// other file is text.
func VaultFileIsBinary(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".p12", ".pfx":
		return true
	}
	return false
}

type vaultListResponse struct {
	Items []VaultItem `json:"items"`
}

// VaultFileUpload is a text file to keep: its name, its contents (text, see
// IsVaultText) and its media type (the server guesses it from the name when
// empty).
type VaultFileUpload struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType,omitempty"`
	Content     string `json:"content"`
}

// IsVaultText reports whether a file's contents are text the vault keeps:
// UTF-8 without control characters other than tabs and line breaks, like a
// .p8 key, a .pem or a .env. The server refuses any other file but a .p12 or
// .pfx (VaultFileIsBinary).
func IsVaultText(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

// VaultSetRequest saves an item: a nil field keeps what the item has. Value
// and File are one or the other.
type VaultSetRequest struct {
	Value       *string          `json:"value,omitempty"`
	File        *VaultFileUpload `json:"file,omitempty"`
	Description *string          `json:"description,omitempty"`
	Tags        *[]string        `json:"tags,omitempty"`
}

// VaultSetResult is the saved item (its masked value) and whether it is new.
type VaultSetResult struct {
	Item    VaultItem `json:"item"`
	Created bool      `json:"created"`
}

// VaultAccessLog is one read or change of a vault item, as the server
// recorded it.
type VaultAccessLog struct {
	ID            int               `json:"id"`
	ItemName      string            `json:"itemName"`
	Action        string            `json:"action"`
	Outcome       string            `json:"outcome"`
	Channel       string            `json:"channel"`
	Auth          string            `json:"auth"`
	APITokenID    *int              `json:"apiTokenId,omitempty"`
	APITokenName  string            `json:"apiTokenName,omitempty"`
	IP            string            `json:"ip"`
	Country       string            `json:"country,omitempty"`
	Region        string            `json:"region,omitempty"`
	City          string            `json:"city,omitempty"`
	UserAgent     string            `json:"userAgent,omitempty"`
	Client        string            `json:"client,omitempty"`
	ClientVersion string            `json:"clientVersion,omitempty"`
	OS            string            `json:"os,omitempty"`
	OSVersion     string            `json:"osVersion,omitempty"`
	Arch          string            `json:"arch,omitempty"`
	Device        string            `json:"device,omitempty"`
	Hostname      string            `json:"hostname,omitempty"`
	OSUser        string            `json:"osUser,omitempty"`
	Agent         string            `json:"agent,omitempty"`
	AgentSession  string            `json:"agentSession,omitempty"`
	Process       string            `json:"process,omitempty"`
	Cwd           string            `json:"cwd,omitempty"`
	Repository    string            `json:"repository,omitempty"`
	CI            string            `json:"ci,omitempty"`
	RequestID     string            `json:"requestId,omitempty"`
	Extra         map[string]string `json:"extra,omitempty"`
	CreatedAt     time.Time         `json:"createdAt"`
}

// VaultAccessPage is a page of the access log, newest first.
type VaultAccessPage struct {
	Items      []VaultAccessLog `json:"items"`
	HasMore    bool             `json:"hasMore"`
	NextBefore *int             `json:"nextBefore,omitempty"`
}

// VaultAccessQuery narrows the access log: one item's rows, some actions,
// at most Limit rows older than the row Before.
type VaultAccessQuery struct {
	Name    string
	Actions []string
	Limit   int
	Before  int
}

func vaultRequest[T any, R any](ctx context.Context, endpoint Endpoint, method, path string, payload T, resp *R) error {
	return SendHTTPRequestJSON(HTTPRequestOptions[T, R]{
		Context:  ctx,
		Endpoint: endpoint,
		Method:   method,
		Path:     path,
		Payload:  payload,
		Response: resp,
		Timeout:  30 * time.Second,
		Headers:  VaultRequestHeaders(ctx),
	})
}

// ListVault lists the user's items whose name holds search (any case) and
// that carry every one of tags (any case).
func ListVault(ctx context.Context, endpoint Endpoint, search string, tags []string) ([]VaultItem, error) {
	q := url.Values{}
	if s := strings.TrimSpace(search); s != "" {
		q.Set("q", s)
	}
	if len(tags) > 0 {
		q.Set("tags", strings.Join(tags, ","))
	}
	path := "/api/v1/vault"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var resp vaultListResponse
	if err := vaultRequest[any](ctx, endpoint, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Items == nil {
		resp.Items = []VaultItem{}
	}
	return resp.Items, nil
}

// GetVaultItem reads the user's item called name, with its full value (or a
// file's bytes) when full is set.
func GetVaultItem(ctx context.Context, endpoint Endpoint, name string, full bool) (*VaultItemWithValue, error) {
	path := "/api/v1/vault/" + url.PathEscape(name)
	if full {
		path += "?full=true"
	}
	var resp VaultItemWithValue
	if err := vaultRequest[any](ctx, endpoint, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// SetVaultItem creates the user's item called name or updates it.
func SetVaultItem(ctx context.Context, endpoint Endpoint, name string, req VaultSetRequest) (*VaultSetResult, error) {
	var resp VaultSetResult
	if err := vaultRequest(ctx, endpoint, http.MethodPut, "/api/v1/vault/"+url.PathEscape(name), req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ListVaultAccess reads the vault's access log, or one item's.
func ListVaultAccess(ctx context.Context, endpoint Endpoint, query VaultAccessQuery) (*VaultAccessPage, error) {
	q := url.Values{}
	if n := strings.TrimSpace(query.Name); n != "" {
		q.Set("name", n)
	}
	if len(query.Actions) > 0 {
		q.Set("actions", strings.Join(query.Actions, ","))
	}
	if query.Limit > 0 {
		q.Set("limit", strconv.Itoa(query.Limit))
	}
	if query.Before > 0 {
		q.Set("before", strconv.Itoa(query.Before))
	}
	path := "/api/v1/vault-access"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var resp VaultAccessPage
	if err := vaultRequest[any](ctx, endpoint, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Items == nil {
		resp.Items = []VaultAccessLog{}
	}
	return &resp, nil
}
