package model

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The vault's REST API on the server (`/api/v1/vault`, docs/vault-api-spec.md
// in the server repository): list, read and save secrets by name. There is no
// delete: the web and the apps delete.

// VaultItem is one of the user's vault items as the server sends it.
type VaultItem struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Tags        []string  `json:"tags"`
	MaskedValue string    `json:"maskedValue"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// VaultItemWithValue is a read item: Value is the full value when Masked is
// false, else the masked one.
type VaultItemWithValue struct {
	VaultItem
	Value  string `json:"value"`
	Masked bool   `json:"masked"`
}

type vaultListResponse struct {
	Items []VaultItem `json:"items"`
}

// VaultSetRequest saves an item: a nil field keeps what the item has.
type VaultSetRequest struct {
	Value       *string   `json:"value,omitempty"`
	Description *string   `json:"description,omitempty"`
	Tags        *[]string `json:"tags,omitempty"`
}

// VaultSetResult is the saved item (its masked value) and whether it is new.
type VaultSetResult struct {
	Item    VaultItem `json:"item"`
	Created bool      `json:"created"`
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
	err := SendHTTPRequestJSON(HTTPRequestOptions[any, vaultListResponse]{
		Context:  ctx,
		Endpoint: endpoint,
		Method:   http.MethodGet,
		Path:     path,
		Response: &resp,
	})
	if err != nil {
		return nil, err
	}
	if resp.Items == nil {
		resp.Items = []VaultItem{}
	}
	return resp.Items, nil
}

// GetVaultItem reads the user's item called name, with its full value when
// full is set.
func GetVaultItem(ctx context.Context, endpoint Endpoint, name string, full bool) (*VaultItemWithValue, error) {
	path := "/api/v1/vault/" + url.PathEscape(name)
	if full {
		path += "?full=true"
	}
	var resp VaultItemWithValue
	err := SendHTTPRequestJSON(HTTPRequestOptions[any, VaultItemWithValue]{
		Context:  ctx,
		Endpoint: endpoint,
		Method:   http.MethodGet,
		Path:     path,
		Response: &resp,
	})
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// SetVaultItem creates the user's item called name or updates it.
func SetVaultItem(ctx context.Context, endpoint Endpoint, name string, req VaultSetRequest) (*VaultSetResult, error) {
	var resp VaultSetResult
	err := SendHTTPRequestJSON(HTTPRequestOptions[VaultSetRequest, VaultSetResult]{
		Context:  ctx,
		Endpoint: endpoint,
		Method:   http.MethodPut,
		Path:     "/api/v1/vault/" + url.PathEscape(name),
		Payload:  req,
		Response: &resp,
	})
	if err != nil {
		return nil, err
	}
	return &resp, nil
}
