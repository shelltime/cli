package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"
)

// AppApprovalTicket is a sign-in request waiting for approval in the ShellTime
// app.
type AppApprovalTicket struct {
	RequestID string `json:"requestId"`
	// PollToken authenticates our polls; only this CLI has it
	PollToken string `json:"pollToken"`
	// MatchCode is also shown in the app, so the user can check the request
	// they approve is this one. A QR request has it only once a phone scanned
	// the code, in the poll's result.
	MatchCode string `json:"matchCode"`
	// URL is what a QR request's code holds; empty for a request by email
	URL       string `json:"url"`
	ExpiresIn int    `json:"expiresIn"`
	// Interval is the number of seconds between polls
	Interval int `json:"interval"`
}

type AppApprovalStatus string

const (
	AppApprovalPending AppApprovalStatus = "pending"
	// AppApprovalScanned: a phone scanned the QR code and hasn't answered yet
	AppApprovalScanned  AppApprovalStatus = "scanned"
	AppApprovalApproved AppApprovalStatus = "approved"
	AppApprovalDenied   AppApprovalStatus = "denied"
	AppApprovalExpired  AppApprovalStatus = "expired"
)

type AppApprovalPollResult struct {
	Status    AppApprovalStatus `json:"status"`
	ExpiresIn int               `json:"expiresIn,omitempty"`
	// MatchCode comes with AppApprovalScanned
	MatchCode string `json:"matchCode,omitempty"`
	// OpenToken is set on the one poll that collects an approved request
	OpenToken *struct {
		ID    int    `json:"id"`
		Token string `json:"token"`
	} `json:"openToken,omitempty"`
}

// AppApprovalError is the API refusing a request, with its message for the user.
type AppApprovalError struct {
	StatusCode int
	Message    string
}

func (e *AppApprovalError) Error() string {
	return fmt.Sprintf("app approval: HTTP %d: %s", e.StatusCode, e.Message)
}

// AppApprovalService signs the CLI in by having the user approve it in the
// ShellTime app.
type AppApprovalService interface {
	// Request pushes a sign-in request to the iOS app of the account with this email.
	Request(ctx context.Context, email string) (AppApprovalTicket, error)
	// RequestQR starts a request the user approves by scanning the ticket's URL as a QR code.
	RequestQR(ctx context.Context) (AppApprovalTicket, error)
	// Poll reports the request's status; the first poll after approval carries the token.
	Poll(ctx context.Context, requestID, pollToken string) (AppApprovalPollResult, error)
}

type appApprovalService struct {
	config ShellTimeConfig
}

func NewAppApprovalService(config ShellTimeConfig) AppApprovalService {
	return appApprovalService{config: config}
}

type appApprovalRequestBody struct {
	Email     string `json:"email,omitempty"`
	Client    string `json:"client"`
	Hostname  string `json:"hostname"`
	OS        string `json:"os"`
	OSVersion string `json:"osVersion"`
}

type appApprovalPollBody struct {
	RequestID string `json:"requestId"`
	PollToken string `json:"pollToken"`
}

func (s appApprovalService) Request(ctx context.Context, email string) (AppApprovalTicket, error) {
	body := newAppApprovalRequestBody()
	body.Email = email
	var ticket AppApprovalTicket
	err := s.post(ctx, "/app-approval/request", body, &ticket)
	return ticket, err
}

func (s appApprovalService) RequestQR(ctx context.Context) (AppApprovalTicket, error) {
	var ticket AppApprovalTicket
	if err := s.post(ctx, "/qr/request", newAppApprovalRequestBody(), &ticket); err != nil {
		return ticket, err
	}
	if ticket.URL == "" {
		return ticket, errors.New("the server sent no code")
	}
	return ticket, nil
}

// newAppApprovalRequestBody says which machine is signing in: the app shows it.
func newAppApprovalRequestBody() appApprovalRequestBody {
	sysInfo, err := GetOSAndVersion()
	if err != nil {
		slog.Error("failed to get OS version", slog.Any("err", err))
		sysInfo = &SysInfo{Os: "unknown", Version: "unknown"}
	}
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}
	return appApprovalRequestBody{
		Client:    "cli",
		Hostname:  hostname,
		OS:        sysInfo.Os,
		OSVersion: sysInfo.Version,
	}
}

func (s appApprovalService) Poll(ctx context.Context, requestID, pollToken string) (AppApprovalPollResult, error) {
	var result AppApprovalPollResult
	err := s.post(ctx, "/app-approval/poll", appApprovalPollBody{RequestID: requestID, PollToken: pollToken}, &result)
	return result, err
}

// post sends an unauthenticated request: the CLI has no token yet.
func (s appApprovalService) post(ctx context.Context, path string, payload, result any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.config.APIEndpoint+"/api/v1/auth"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", fmt.Sprintf("shelltimeCLI@%s", commitID))

	resp, err := NewHTTPClient(30 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		message := http.StatusText(resp.StatusCode)
		var errResp errorResponse
		if json.Unmarshal(buf, &errResp) == nil && errResp.ErrorMessage != "" {
			message = errResp.ErrorMessage
		}
		return &AppApprovalError{StatusCode: resp.StatusCode, Message: message}
	}
	return json.Unmarshal(buf, result)
}
