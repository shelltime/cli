package commands

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/gookit/color"
	"github.com/stretchr/testify/assert"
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
	assert.Empty(t, report(fmt.Errorf("sign in: %w", ErrAuthNotApproved)))
	assert.Empty(t, report(ErrVaultFailed))
	assert.Empty(t, report(ErrInitIncomplete))
	assert.Empty(t, report(&VaultRunExitError{Code: 2}))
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
