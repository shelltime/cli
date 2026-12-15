package commands

import (
	"errors"
	"fmt"
	"io"

	"github.com/gookit/color"
)

// alreadyReported are the errors whose command printed why it failed; main only needs
// their exit code.
var alreadyReported = []error{ErrDoctorFoundProblems, ErrAuthNotApproved, ErrVaultFailed, ErrInitIncomplete}

// ExitCode is the process exit code for what a command returned: 0 without an error,
// the code of the command `vault run` ran, else 1. A command that failed must not exit
// 0, or a script (and `shelltime init` piped from the installer) reads it as done.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var runExit *VaultRunExitError
	if errors.As(err, &runExit) {
		return runExit.Code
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
	for _, reported := range alreadyReported {
		if errors.Is(err, reported) {
			return
		}
	}
	_, _ = fmt.Fprintln(w, color.Red.Sprintf("Error: %v", err))
}
