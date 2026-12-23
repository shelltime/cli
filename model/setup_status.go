package model

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// fetchSetupStatusQuery reads the account the token belongs to and the newest command the server
// has from it, on any computer.
const fetchSetupStatusQuery = `query fetchCLISetupStatus {
	fetchUser {
		login
		setup {
			lastCommandAt
		}
	}
}`

// SetupStatus is what the server knows about an account when a computer is set up.
type SetupStatus struct {
	Login string
	// Known is false when the server is too old to say whether it has commands
	Known         bool
	LastCommandAt *time.Time
}

type setupStatusResponse struct {
	FetchUser struct {
		Login string `json:"login"`
		Setup *struct {
			LastCommandAt *time.Time `json:"lastCommandAt"`
		} `json:"setup"`
	} `json:"fetchUser"`
}

// FetchSetupStatus asks the server who the config's token belongs to and when it last received a
// command. A server without the setup field, an older one, answers with the login alone.
func FetchSetupStatus(ctx context.Context, config ShellTimeConfig) (SetupStatus, error) {
	ctx, span := modelTracer.Start(ctx, "setupStatus.fetch")
	defer span.End()

	var result GraphQLResponse[setupStatusResponse]
	err := SendGraphQLRequest(GraphQLRequestOptions[GraphQLResponse[setupStatusResponse]]{
		Context: ctx,
		Endpoint: Endpoint{
			Token:       config.Token,
			APIEndpoint: config.APIEndpoint,
		},
		Query:    fetchSetupStatusQuery,
		Response: &result,
		Timeout:  5 * time.Second,
	})
	if err == nil {
		status := SetupStatus{Login: result.Data.FetchUser.Login}
		if setup := result.Data.FetchUser.Setup; setup != nil {
			status.Known = true
			status.LastCommandAt = setup.LastCommandAt
		}
		return status, nil
	}

	// A server that couldn't be reached or refused the token says the same twice, and so does
	// whatever answers 403 in front of it: both questions go to the same address
	if _, unreachable := errors.AsType[*url.Error](err); unreachable {
		return SetupStatus{}, err
	}
	if status, ok := errors.AsType[*HTTPStatusError](err); ok && (status.StatusCode == 401 || status.StatusCode == 403) {
		return SetupStatus{}, err
	}
	profile, err := FetchCurrentUserProfile(ctx, config)
	if err != nil {
		return SetupStatus{}, err
	}
	return SetupStatus{Login: profile.FetchUser.Login}, nil
}
