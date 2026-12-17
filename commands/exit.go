package commands

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"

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

// commandExitError is the exit of a command `q` ran for the user, which main exits with,
// like the one `vault run` ran (VaultRunExitError).
type commandExitError struct {
	code int
	err  error
}

func (e commandExitError) Error() string { return e.err.Error() }
func (e commandExitError) Unwrap() error { return e.err }

// ranCommandExit is the exit code of a command ShellTime ran for the user: its own code,
// or 128 + the signal that killed it, as a shell reports it.
func ranCommandExit(exitErr *exec.ExitError) int {
	code := exitErr.ExitCode()
	if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal())
	}
	if code <= 0 {
		code = 1
	}
	return code
}

// isOutcome says err is how the command ended, not a fault of ShellTime's: the exit of a
// command `vault run` or `q` ran, a usage error, or one of the alreadyReported
// sentinels. Neither main's log nor its error line needs it. This is the one list of
// them: ReportError and ShouldLog both read it.
func isOutcome(err error) bool {
	if _, ok := errors.AsType[*VaultRunExitError](err); ok {
		return true
	}
	if _, ok := errors.AsType[commandExitError](err); ok {
		return true
	}
	if _, ok := errors.AsType[usageError](err); ok {
		return true
	}
	for _, sentinel := range alreadyReported {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return false
}

// ShouldLog says whether main writes err to the log file: every failure, but not how a
// command ended (isOutcome) or a mistyped flag, which tell nothing to look into. A sign-in
// through the app that didn't complete is still logged, as before: it may be a request
// that never reached the server, and the log tells a timeout from a denial afterwards.
func ShouldLog(err error) bool {
	return err != nil && (!isOutcome(err) || errors.Is(err, ErrAuthNotApproved))
}

// hookUsageError is the OnUsageError of a command the shell hooks run: a flag it doesn't
// know is neither printed nor logged (the logger isn't set up before an action runs, so
// a log line would land on stderr at every prompt), and it exits 0, like any failure of
// a hook command. A hook script newer than the binary is fixed by `shelltime hooks install`.
func hookUsageError(_ *cli.Context, err error, _ bool) error {
	return hookError{usageError{err}}
}

// usageError is a flag or argument the command doesn't take. It is shown where it
// happened (or, for a hook command, not at all) and is nothing to log: the logger isn't
// even set up before a command's action runs, so a log line would land on stderr.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// ExitCode is the process exit code for what a command returned: 0 without an error or
// for a shell hook's failure, the code of the command `vault run` or `q` ran, else 1. A
// command that failed must not exit 0, or a script (and `shelltime init` piped from the
// installer) reads it as done. Only those two pass a child's code on: any other command
// whose subprocess failed (systemctl in `daemon install`, say) exits 1.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if _, ok := errors.AsType[hookError](err); ok {
		return 0
	}
	if runExit, ok := errors.AsType[*VaultRunExitError](err); ok {
		return runExit.Code
	}
	if ran, ok := errors.AsType[commandExitError](err); ok {
		return ran.code
	}
	return 1
}

// ReportError prints why a command failed to w (stderr), unless the command printed it
// already. Without it a failed command said nothing in the terminal: `shelltime init`
// that couldn't reach the API stopped after "Initializing ShellTime..." and the reason
// was only in ~/.shelltime/log.log.
func ReportError(w io.Writer, err error) {
	if err == nil || isOutcome(err) {
		return
	}
	if _, ok := errors.AsType[reportedError](err); ok {
		return
	}
	if _, ok := errors.AsType[hookError](err); ok {
		return
	}
	_, _ = fmt.Fprintln(w, color.Red.Sprintf("Error: %v", err))
}

// UsageError is the OnUsageError of the app and of every command without its own: it
// prints what urfave/cli's default prints (the error, a "Did you mean" for a mistyped
// flag, and the command's help unless it hides it) and returns
// the error as a usageError, so main exits 1 without printing or logging it again.
func UsageError(cCtx *cli.Context, err error, isSubcommand bool) error {
	_, _ = fmt.Fprintf(cCtx.App.Writer, "Incorrect Usage: %s\n\n", err)
	if suggestion := suggestFlag(cCtx, err, isSubcommand); suggestion != "" {
		_, _ = fmt.Fprintf(cCtx.App.Writer, cli.SuggestDidYouMeanTemplate+"\n\n", suggestion)
	}
	if lineage := cCtx.Lineage(); isSubcommand && len(lineage) > 1 && cCtx.Command != nil {
		if !cCtx.Command.HideHelp {
			_ = cli.ShowCommandHelp(lineage[1], cCtx.Command.Name)
		}
	} else if !cCtx.App.HideHelp {
		_ = cli.ShowAppHelp(cCtx)
	}
	return usageError{err}
}

// suggestFlag is the flag the user likely meant by an unknown one, as urfave/cli's
// default handler suggests it while app.Suggest is on; "" for none.
func suggestFlag(cCtx *cli.Context, err error, isSubcommand bool) string {
	if !cCtx.App.Suggest || cli.SuggestFlag == nil {
		return ""
	}
	name, ok := strings.CutPrefix(err.Error(), "flag provided but not defined: -")
	if !ok {
		return ""
	}
	flags, hideHelp := cCtx.App.Flags, cCtx.App.HideHelp
	if isSubcommand && cCtx.Command != nil {
		flags, hideHelp = cCtx.Command.Flags, cCtx.Command.HideHelp
	}
	return cli.SuggestFlag(flags, name, hideHelp)
}

// SetUsageErrors gives every command in cmds, subcommands included, that has no
// OnUsageError of its own UsageError.
func SetUsageErrors(cmds []*cli.Command) {
	for _, c := range cmds {
		if c.OnUsageError == nil {
			c.OnUsageError = UsageError
		}
		SetUsageErrors(c.Subcommands)
	}
}
