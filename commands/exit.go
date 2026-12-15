package commands

import (
	"errors"
	"fmt"
	"io"
	"os/exec"

	"github.com/gookit/color"
	"github.com/urfave/cli/v2"
)

// alreadyReported are the errors whose command printed why it failed; main only needs
// their exit code.
var alreadyReported = []error{ErrDoctorFoundProblems, ErrAuthNotApproved, ErrVaultFailed, ErrInitIncomplete}

// reportedError is an error whose command already printed why it failed, in its own
// words: main adds only the exit code.
type reportedError struct{ err error }

func (e reportedError) Error() string { return e.err.Error() }
func (e reportedError) Unwrap() error { return e.err }

// reported marks err as one its command already printed. A command that prints its own
// failure line returns reported(err), or main would print the same failure again.
func reported(err error) error {
	if err == nil {
		return nil
	}
	return reportedError{err}
}

// hookError is the failure of a command the shell hooks run on every command or shell
// start (track, gc). main logs it and exits 0: a non-zero code would become the status
// the prompt shows after every command, for as long as the failure lasts (offline, say).
type hookError struct{ err error }

func (e hookError) Error() string { return e.err.Error() }
func (e hookError) Unwrap() error { return e.err }

// hookAction wraps the action of a command the shell hooks run, so its failure never
// fails the shell.
func hookAction(action cli.ActionFunc) cli.ActionFunc {
	return func(c *cli.Context) error {
		if err := action(c); err != nil {
			return hookError{err}
		}
		return nil
	}
}

// ExitCode is the process exit code for what a command returned: 0 without an error or
// for a shell hook's failure, the code of the command `vault run` or `q` ran, else 1. A command that failed must not exit
// 0, or a script (and `shelltime init` piped from the installer) reads it as done.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var hook hookError
	if errors.As(err, &hook) {
		return 0
	}
	var runExit *VaultRunExitError
	if errors.As(err, &runExit) {
		return runExit.Code
	}
	// A command `q` ran: its own code, like `vault run`
	var ran *exec.ExitError
	if errors.As(err, &ran) && ran.ExitCode() > 0 {
		return ran.ExitCode()
	}
	return 1
}

// ReportError prints why a command failed to w (stderr), unless the command printed it
// already. Without it a failed command said nothing in the terminal: `shelltime init`
// that couldn't reach the API stopped after "Initializing ShellTime..." and the reason
// was only in ~/.shelltime/log.log.
func ReportError(w io.Writer, err error) {
	if err == nil {
		return
	}
	var runExit *VaultRunExitError
	if errors.As(err, &runExit) {
		return
	}
	var marked reportedError
	if errors.As(err, &marked) {
		return
	}
	var hook hookError
	if errors.As(err, &hook) {
		return
	}
	for _, sentinel := range alreadyReported {
		if errors.Is(err, sentinel) {
			return
		}
	}
	_, _ = fmt.Fprintln(w, color.Red.Sprintf("Error: %v", err))
}
