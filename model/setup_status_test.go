package model

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchSetupStatus(t *testing.T) {
	var requests int
	fetch := func(t *testing.T, answer func(query string) (int, string)) (SetupStatus, error) {
		requests = 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			var body graphQLRequestBody
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			status, reply := answer(body.Query)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(reply))
		}))
		defer server.Close()
		return FetchSetupStatus(context.Background(), ShellTimeConfig{Token: "tok", APIEndpoint: server.URL})
	}

	t.Run("the login and the last command", func(t *testing.T) {
		status, err := fetch(t, func(string) (int, string) {
			return 200, `{"data":{"fetchUser":{"login":"ada","setup":{"lastCommandAt":"2026-12-23T08:00:00Z"}}}}`
		})
		require.NoError(t, err)
		assert.Equal(t, "ada", status.Login)
		assert.True(t, status.Known)
		assert.True(t, status.LastCommandAt.Equal(time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)))
	})

	t.Run("no command yet", func(t *testing.T) {
		status, err := fetch(t, func(string) (int, string) {
			return 200, `{"data":{"fetchUser":{"login":"ada","setup":{"lastCommandAt":null}}}}`
		})
		require.NoError(t, err)
		assert.Equal(t, SetupStatus{Login: "ada", Known: true}, status)
	})

	t.Run("an older server says who it is", func(t *testing.T) {
		status, err := fetch(t, func(query string) (int, string) {
			if strings.Contains(query, "setup") {
				return 200, `{"errors":[{"message":"Cannot query field \"setup\" on type \"User\"."}]}`
			}
			return 200, `{"data":{"fetchUser":{"id":1,"login":"ada"}}}`
		})
		require.NoError(t, err)
		assert.Equal(t, SetupStatus{Login: "ada"}, status)
	})

	t.Run("a refused token is asked about once", func(t *testing.T) {
		_, err := fetch(t, func(string) (int, string) { return 401, `{"code":401,"error":"token expired"}` })
		var status *HTTPStatusError
		require.ErrorAs(t, err, &status)
		assert.Equal(t, 401, status.StatusCode)
		assert.Equal(t, 1, requests)
	})

	t.Run("an unreachable server", func(t *testing.T) {
		_, err := FetchSetupStatus(context.Background(), ShellTimeConfig{Token: "tok", APIEndpoint: "http://127.0.0.1:1"})
		require.Error(t, err)
	})
}
