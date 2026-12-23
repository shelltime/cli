package commands

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace/noop"
)

func setupDotfilesTest(t *testing.T) *model.MockConfigService {
	t.Helper()
	otel.SetTracerProvider(noop.NewTracerProvider())
	SKIP_LOGGER_SETTINGS = true
	orig := configService
	mc := model.NewMockConfigService(t)
	configService = mc
	t.Cleanup(func() { configService = orig })
	return mc
}

// --- printPullResults (pure-ish stdout glue) ----------------------------------

func TestPrintPullResults(t *testing.T) {
	updated := []dotfilePullFileResult{{path: "~/.zshrc", isSuccess: true}, {path: "~/.zprofile", isSuccess: true}}
	tests := []struct {
		name   string
		result map[model.DotfileAppName][]dotfilePullFileResult
		dryRun bool
		want   string
	}{
		{name: "nothing on the server", want: "No dotfiles to pull"},
		{
			name:   "all up to date",
			result: map[model.DotfileAppName][]dotfilePullFileResult{model.AppBash: {{path: "~/.bashrc", isSkipped: true}}},
			want:   "✅ 1 dotfile already up to date",
		},
		{
			name: "updated, failed and up to date",
			result: map[model.DotfileAppName][]dotfilePullFileResult{
				model.AppZsh:  updated,
				model.AppBash: {{path: "~/.bash_profile", isFailed: true}, {path: "~/.bashrc", isSkipped: true}},
			},
			want: "✅ Updated 2 dotfiles:\n   ~/.zprofile\n   ~/.zshrc\n❌ Failed to update 1 dotfile:\n   ~/.bash_profile\n1 already up to date",
		},
		{
			name:   "dry run",
			result: map[model.DotfileAppName][]dotfilePullFileResult{model.AppZsh: updated},
			dryRun: true,
			want:   "Would update 2 dotfiles",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := captureStdout(t, func() {
				color.SetOutput(os.Stdout)
				defer color.ResetOutput()
				printPullResults(tt.result, tt.dryRun)
			})
			assert.Equal(t, tt.want, stripANSI(out))
		})
	}
}

// --- pushDotfiles action ------------------------------------------------------

func TestPushDotfiles_ConfigReadError(t *testing.T) {
	mc := setupDotfilesTest(t)
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, assert.AnError)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	err := app.Run(context.Background(), []string{"t", "dotfiles", "push"})
	require.Error(t, err)
	assert.Equal(t, assert.AnError, err)
}

func TestPushDotfiles_NoToken(t *testing.T) {
	mc := setupDotfilesTest(t)
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{Token: ""}, nil)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	err := app.Run(context.Background(), []string{"t", "dotfiles", "push"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no token found")
}

func TestPushDotfiles_NoDotfilesFound(t *testing.T) {
	mc := setupDotfilesTest(t)
	// Empty HOME so no app collects any dotfiles -> "No dotfiles found to push".
	t.Setenv("HOME", t.TempDir())
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		Token:       "tok",
		APIEndpoint: "https://example.invalid",
		WebEndpoint: "https://shelltime.xyz",
	}, nil)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	// Filter to a single app to keep collection minimal and deterministic.
	err := app.Run(context.Background(), []string{"t", "dotfiles", "push", "--apps", "bash"})
	require.NoError(t, err)
}

func TestPushDotfiles_UnknownAppStillSucceeds(t *testing.T) {
	mc := setupDotfilesTest(t)
	t.Setenv("HOME", t.TempDir())
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		Token:       "tok",
		APIEndpoint: "https://example.invalid",
		WebEndpoint: "https://shelltime.xyz",
	}, nil)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	// Unknown app name -> warned, selectedApps empty -> no dotfiles -> nil.
	err := app.Run(context.Background(), []string{"t", "dotfiles", "push", "--apps", "not-a-real-app"})
	require.NoError(t, err)
}

// --- pullDotfiles action ------------------------------------------------------

func TestPullDotfiles_ConfigReadError(t *testing.T) {
	mc := setupDotfilesTest(t)
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{}, assert.AnError)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	err := app.Run(context.Background(), []string{"t", "dotfiles", "pull"})
	require.Error(t, err)
	assert.Equal(t, assert.AnError, err)
}

func TestPullDotfiles_NoToken(t *testing.T) {
	mc := setupDotfilesTest(t)
	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{Token: ""}, nil)
	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	err := app.Run(context.Background(), []string{"t", "dotfiles", "pull"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no token found")
}

func TestPullDotfiles_FetchError(t *testing.T) {
	mc := setupDotfilesTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "boom")
	}))
	t.Cleanup(server.Close)

	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		Token:       "tok",
		APIEndpoint: server.URL,
		WebEndpoint: "https://shelltime.xyz",
	}, nil)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	err := app.Run(context.Background(), []string{"t", "dotfiles", "pull"})
	require.Error(t, err)
}

func TestPullDotfiles_NoDotfilesOnServer(t *testing.T) {
	mc := setupDotfilesTest(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"fetchUser":{"id":1,"dotfiles":{"totalCount":0,"apps":[]}}}}`)
	}))
	t.Cleanup(server.Close)

	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		Token:       "tok",
		APIEndpoint: server.URL,
		WebEndpoint: "https://shelltime.xyz",
	}, nil)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	// Empty apps list -> "No dotfiles found on server", returns nil.
	err := app.Run(context.Background(), []string{"t", "dotfiles", "pull"})
	require.NoError(t, err)
}

func TestPullDotfiles_DryRunProcessesServerDotfile(t *testing.T) {
	mc := setupDotfilesTest(t)
	// Isolated HOME ensures the local ~/.bashrc doesn't exist (so it's "not
	// equal" and would be updated), and dry-run means nothing is actually
	// written to disk.
	t.Setenv("HOME", t.TempDir())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"data": {
				"fetchUser": {
					"id": 42,
					"dotfiles": {
						"totalCount": 1,
						"apps": [
							{
								"app": "bash",
								"files": [
									{
										"path": "~/.bashrc",
										"records": [
											{
												"id": 1,
												"content": "export FROM_SERVER=1\n",
												"contentHash": "h",
												"size": 20,
												"fileType": "bash",
												"host": {"id": 0, "hostname": ""},
												"createdAt": "2024-01-01T00:00:00Z",
												"updatedAt": "2024-01-02T00:00:00Z"
											}
										]
									}
								]
							}
						]
					}
				}
			}
		}`)
	}))
	t.Cleanup(server.Close)

	mc.On("ReadConfigFile", mock.Anything).Return(model.ShellTimeConfig{
		Token:       "tok",
		APIEndpoint: server.URL,
		WebEndpoint: "https://shelltime.xyz",
	}, nil)

	app := &cli.Command{Name: "t", Commands: []*cli.Command{DotfilesCommand}}
	// dry-run: exercises the deep processing path (record selection, IsEqual,
	// Backup, Save) without mutating any real files, then printPullResults.
	err := app.Run(context.Background(), []string{"t", "dotfiles", "pull", "--dry-run"})
	require.NoError(t, err)
}
