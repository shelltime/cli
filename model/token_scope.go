package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
)

// reasonInsufficientScope is the `reason` of the 403 the server gives an API token for
// something its permissions don't cover.
const reasonInsufficientScope = "insufficient_scope"

// CLITokenScopes are the permissions the CLI and its daemon use, which a sign-in gives.
var CLITokenScopes = []string{
	"commands:read", "commands:write",
	"agents:read", "agents:write",
	"editor:write",
	"vault:read", "vault:write",
	"dotfiles:read", "dotfiles:write",
	"ai:use",
}

// IsInsufficientScope reports whether err is the server refusing the token for lack of a
// permission. The answer stays the same until somebody changes the token, so sending the same
// again is no use. With several endpoints err holds each one's failure, and all of them have
// to be such a refusal.
func IsInsufficientScope(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		errs := joined.Unwrap()
		return len(errs) > 0 && !slices.ContainsFunc(errs, func(e error) bool { return !IsInsufficientScope(e) })
	}
	statusErr, ok := errors.AsType[*HTTPStatusError](err)
	return ok && statusErr.StatusCode == http.StatusForbidden && statusErr.Reason == reasonInsufficientScope
}

// newHTTPStatusError reads the server's answer to a request it refused: `{code, error}`, or
// the first error of a GraphQL answer.
func newHTTPStatusError(statusCode int, body []byte) *HTTPStatusError {
	result := &HTTPStatusError{StatusCode: statusCode, Message: fmt.Sprintf("HTTP error: %d", statusCode)}
	var answer struct {
		Message string `json:"error"`
		Reason  string `json:"reason"`
		Scope   string `json:"scope"`
		Errors  []struct {
			Message    string `json:"message"`
			Extensions struct {
				Message string `json:"message"`
				Reason  string `json:"reason"`
				Scope   string `json:"scope"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return result
	}
	result.Reason, result.Scope = answer.Reason, answer.Scope
	message := answer.Message
	if message == "" && len(answer.Errors) > 0 {
		first := answer.Errors[0]
		result.Reason, result.Scope = first.Extensions.Reason, first.Extensions.Scope
		message = first.Extensions.Message
		if message == "" {
			message = first.Message
		}
	}
	if message != "" {
		result.Message = message
	}
	if IsInsufficientScope(result) && result.Scope != "" {
		result.Message = fmt.Sprintf("this API token doesn't have the %s permission. Add it in Settings > API Tokens on the web, or run `shelltime auth` to sign in with a new token", result.Scope)
	}
	return result
}

// TokenInfo is what the config's token may do.
type TokenInfo struct {
	ID int `json:"id"`
	// Scopes lists every permission for a token with full access
	Scopes []string `json:"scopes"`
	// FullAccess is a token from before permissions
	FullAccess bool `json:"fullAccess"`
}

// MissingCLIScopes are the permissions the CLI uses and the token doesn't have.
func (t TokenInfo) MissingCLIScopes() []string {
	if t.FullAccess {
		return nil
	}
	var missing []string
	for _, scope := range CLITokenScopes {
		if !slices.Contains(t.Scopes, scope) {
			missing = append(missing, scope)
		}
	}
	return missing
}

// FetchTokenInfo asks the server what the token may do. A server from before permissions
// answers 404.
func FetchTokenInfo(ctx context.Context, endpoint Endpoint) (TokenInfo, error) {
	ctx, span := modelTracer.Start(ctx, "token.info")
	defer span.End()

	var info TokenInfo
	err := SendHTTPRequestJSON(HTTPRequestOptions[any, TokenInfo]{
		Context:  ctx,
		Endpoint: endpoint,
		Method:   http.MethodGet,
		Path:     "/api/v1/token",
		Response: &info,
		Timeout:  5 * time.Second,
	})
	return info, err
}
