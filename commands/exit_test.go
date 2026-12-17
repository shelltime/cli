package commands

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"testing"

	"github.com/gookit/color"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestExitCode(t *testing.T) {
	assert.Equal(t, 0, ExitCode(nil))
	assert.Equal(t, 1, ExitCode(errors.New("handshake init error")))
	assert.Equal(t, 1, ExitCode(ErrDoctorFoundProblems))
	assert.Equal(t, 1, ExitCode(fmt.Errorf("sign in: %w", ErrAuthNotApproved)))
	assert.Equal(t, 1, ExitCode(ErrVaultFailed))
	assert.Equal(t, 1, ExitCode(ErrInitIncomplete))
	assert.Equal(t, 3, ExitCode(&VaultRunExitError{Code: 3}))
	assert.Equal(t, 130, ExitCode(fmt.Errorf("run: %w", &VaultRunExitError{Code: 130})))

	// The shell hooks' commands never fail the shell
	assert.Equal(t, 0, ExitCode(hookError{errors.New("sync: dial tcp: no route to host")}))

	// `q` exits with the code of the command it ran
	ran := exec.Command("sh", "-c", "exit 2").Run()
	require.Error(t, ran)
	var exitErr *exec.ExitError
	require.ErrorAs(t, ran, &exitErr)
	assert.Equal(t, 2, ExitCode(commandExitError{code: ranCommandExit(exitErr), err: ran}))

	// Any other command whose subprocess failed exits 1, whatever the subprocess's code
	systemctl := exec.Command("sh", "-c", "exit 5").Run()
	require.Error(t, systemctl)
	assert.Equal(t, 1, ExitCode(fmt.Errorf("failed to start service: %w", systemctl)))
	assert.Equal(t, 1, ExitCode(reported(systemctl)))
}

func TestRanCommandExit(t *testing.T) {
	var exitErr *exec.ExitError
	require.ErrorAs(t, exec.Command("sh", "-c", "exit 3").Run(), &exitErr)
	assert.Equal(t, 3, ranCommandExit(exitErr))

	// Killed by a signal: 128 + the signal, as a shell reports it (SIGTERM is 15)
	require.ErrorAs(t, exec.Command("sh", "-c", "kill -TERM $$").Run(), &exitErr)
	assert.Equal(t, 143, ranCommandExit(exitErr))
}

func TestShouldLog(t *testing.T) {
	assert.False(t, ShouldLog(nil))
	assert.True(t, ShouldLog(errors.New("handshake init error")))
	assert.True(t, ShouldLog(reported(errors.New("disk full"))))
	assert.True(t, ShouldLog(hookError{errors.New("offline")}))

	// How a command ended is nothing to look into
	assert.False(t, ShouldLog(ErrInitIncomplete))
	assert.False(t, ShouldLog(fmt.Errorf("doctor: %w", ErrDoctorFoundProblems)))
	assert.False(t, ShouldLog(ErrVaultFailed))
	assert.True(t, ShouldLog(fmt.Errorf("sign in: %w", ErrAuthNotApproved)), "kept in the log, as before")
	assert.False(t, ShouldLog(&VaultRunExitError{Code: 2}))
	assert.False(t, ShouldLog(commandExitError{code: 2, err: errors.New("exit status 2")}))
}

func TestHookAction(t *testing.T) {
	failing := hookAction(func(context.Context, *cli.Command) error { return errors.New("offline") })
	err := failing(context.Background(), nil)
	assert.EqualError(t, err, "offline")
	assert.Equal(t, 0, ExitCode(err))

	ok := hookAction(func(context.Context, *cli.Command) error { return nil })
	assert.NoError(t, ok(context.Background(), nil))
}

func TestReportError(t *testing.T) {
	defer func(enabled bool) { color.Enable = enabled }(color.Disable())

	report := func(err error) string {
		var out bytes.Buffer
		ReportError(&out, err)
		return out.String()
	}

	assert.Empty(t, report(nil))
	assert.Equal(t, "Error: handshake init error: connection refused\n",
		report(fmt.Errorf("handshake init error: %w", errors.New("connection refused"))))

	// Commands that printed why they failed only need the exit code
	assert.Empty(t, report(ErrDoctorFoundProblems))
	assert.Empty(t, report(hookError{errors.New("offline")}))
	assert.Empty(t, report(fmt.Errorf("sign in: %w", ErrAuthNotApproved)))
	assert.Empty(t, report(ErrVaultFailed))
	assert.Empty(t, report(ErrInitIncomplete))
	assert.Empty(t, report(&VaultRunExitError{Code: 2}))
	assert.Empty(t, report(commandExitError{code: 2, err: errors.New("exit status 2")}))
	assert.Empty(t, report(reported(errors.New("AI service is not available"))))
	assert.Empty(t, report(fmt.Errorf("install: %w", reported(errors.New("disk full")))))
}

func TestReported(t *testing.T) {
	assert.NoError(t, reported(nil))

	cause := errors.New("permission denied")
	err := reported(cause)
	assert.ErrorIs(t, err, cause)
	assert.Equal(t, "permission denied", err.Error())
	assert.Equal(t, 1, ExitCode(err))
}

func TestSetUsageErrors(t *testing.T) {
	own := func(context.Context, *cli.Command, error, bool) error { return nil }
	sub := &cli.Command{Name: "ls"}
	cmds := []*cli.Command{
		{Name: "query"},
		{Name: "doctor", OnUsageError: own},
		{Name: "vault", Commands: []*cli.Command{sub}},
	}
	SetUsageErrors(cmds)
	assert.NotNil(t, cmds[0].OnUsageError)
	assert.NotNil(t, sub.OnUsageError)
	// A command's own handler stays
	assert.Nil(t, cmds[1].OnUsageError(context.Background(), nil, nil, true))
}

func TestUsageErrorPrintsOnce(t *testing.T) {
	var out bytes.Buffer
	app := &cli.Command{
		Name:      "shelltime",
		Writer:    &out,
		ErrWriter: &out,
		Suggest:   true,
		Commands: []*cli.Command{{
			Name:   "query",
			Flags:  []cli.Flag{&cli.BoolFlag{Name: "show-context"}},
			Action: func(context.Context, *cli.Command) error { return nil },
		}},
	}
	app.OnUsageError = UsageError
	SetUsageErrors(app.Commands)

	err := app.Run(context.Background(), []string{"shelltime", "query", "--bogus"})
	require.Error(t, err)
	assert.Equal(t, 1, ExitCode(err))
	assert.Contains(t, out.String(), "Incorrect Usage: flag provided but not defined: -bogus")
	assert.Contains(t, out.String(), "shelltime query")

	// A mistyped flag gets the "Did you mean" the default handler gave
	out.Reset()
	require.Error(t, app.Run(context.Background(), []string{"shelltime", "query", "--sho-context"}))
	assert.Contains(t, out.String(), "Did you mean \"--show-context\"?")

	// A command that hides its help gets none, as with the default handler
	app.Commands[0].HideHelp = true
	out.Reset()
	require.Error(t, app.Run(context.Background(), []string{"shelltime", "query", "--bogus"}))
	assert.Contains(t, out.String(), "Incorrect Usage")
	assert.NotContains(t, out.String(), "USAGE")
	app.Commands[0].HideHelp = false

	// main prints and logs nothing more for it
	var stderr bytes.Buffer
	ReportError(&stderr, err)
	assert.Empty(t, stderr.String())
	assert.False(t, ShouldLog(err))
}

func TestHookCommandsKeepTheirUsageErrors(t *testing.T) {
	SetUsageErrors([]*cli.Command{GCCommand, TrackCommand})
	for _, c := range []*cli.Command{GCCommand, TrackCommand} {
		err := c.OnUsageError(context.Background(), nil, errors.New("flag provided but not defined: -new"), true)
		assert.Equal(t, 0, ExitCode(err), c.Name)
		var out bytes.Buffer
		ReportError(&out, err)
		assert.Empty(t, out.String(), c.Name)
	}
	for _, c := range []*cli.Command{GCCommand, TrackCommand} {
		err := c.OnUsageError(context.Background(), nil, errors.New("flag provided but not defined: -new"), true)
		assert.False(t, ShouldLog(err), "nothing is logged at every shell start: %s", c.Name)
	}
}
