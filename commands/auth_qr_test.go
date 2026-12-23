package commands

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/malamtime/cli/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

const testQRURL = "https://shelltime.xyz/qr/abcdefghijklmnopqrstu"

var testQRTicket = model.AppApprovalTicket{RequestID: "rid", PollToken: "ptok", URL: testQRURL, ExpiresIn: 300, Interval: 2}

func useQRTerminal(t *testing.T, columns, rows int, ok bool) {
	original := qrTerminalSize
	t.Cleanup(func() { qrTerminalSize = original })
	qrTerminalSize = func() (int, int, bool) { return columns, rows, ok }
}

func scannedWith(code string) pollStep {
	return pollStep{result: model.AppApprovalPollResult{Status: model.AppApprovalScanned, MatchCode: code}}
}

func runAuth(t *testing.T, args ...string) (home string, err error) {
	home = t.TempDir()
	t.Setenv("HOME", home)
	app := &cli.Command{Commands: []*cli.Command{AuthCommand}}
	return home, app.Run(context.Background(), append([]string{"shelltime", "auth"}, args...))
}

func TestAuthWithQRCodeSavesTheToken(t *testing.T) {
	useQRTerminal(t, 80, 24, true)
	svc := &fakeAppApproval{ticket: testQRTicket, steps: []pollStep{
		statusStep(model.AppApprovalPending),
		scannedWith("47"),
		scannedWith("47"),
		approvedWith("st_v1_scanned"),
	}}
	useFakeAppApproval(t, svc)

	home, err := runAuth(t, "--qrcode")
	require.NoError(t, err)
	assert.Equal(t, 4, svc.polls)
	content, err := os.ReadFile(filepath.Join(home, model.COMMAND_BASE_STORAGE_FOLDER, "config.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "st_v1_scanned")
}

func TestAuthWithQRCodeNotApproved(t *testing.T) {
	useQRTerminal(t, 80, 24, true)
	for name, steps := range map[string][]pollStep{
		"denied":                 {scannedWith("47"), statusStep(model.AppApprovalDenied)},
		"expired before a scan":  {statusStep(model.AppApprovalExpired)},
		"expired after the scan": {scannedWith("47"), statusStep(model.AppApprovalExpired)},
		"refused":                {{err: &model.AppApprovalError{StatusCode: http.StatusBadRequest, Message: "Invalid sign-in request"}}},
	} {
		t.Run(name, func(t *testing.T) {
			useFakeAppApproval(t, &fakeAppApproval{ticket: testQRTicket, steps: steps})
			_, err := runAuth(t, "--qrcode")
			require.ErrorIs(t, err, ErrAuthNotApproved)
			assert.Equal(t, 1, ExitCode(err))
			// It said why itself
			var out bytes.Buffer
			ReportError(&out, err)
			assert.Empty(t, out.String())
		})
	}
}

func TestAuthWithQRCodeWithoutACode(t *testing.T) {
	useQRTerminal(t, 80, 24, true)
	useFakeAppApproval(t, &fakeAppApproval{err: errors.New("connection refused")})
	_, err := runAuth(t, "--qrcode")
	require.ErrorIs(t, err, ErrAuthNotApproved)
	assert.ErrorContains(t, err, "connection refused")
}

func TestAuthRejectsQRCodeWithAnotherWay(t *testing.T) {
	useQRTerminal(t, 80, 24, true)
	for _, other := range [][]string{{"--token", "abc"}, {"--email", "me@example.com"}} {
		_, err := runAuth(t, append([]string{"--qrcode"}, other...)...)
		assert.ErrorContains(t, err, "--qrcode on its own")
	}
}

// Nothing is asked for or written when there is no room for the code.
func TestAuthWithQRCodeNeedsATerminal(t *testing.T) {
	for name, size := range map[string]struct {
		columns, rows int
		ok            bool
	}{
		"not a terminal": {0, 0, false},
		"narrow":         {39, 24, true},
		"low":            {80, 23, true},
	} {
		t.Run(name, func(t *testing.T) {
			useQRTerminal(t, size.columns, size.rows, size.ok)
			svc := &fakeAppApproval{ticket: testQRTicket, steps: []pollStep{approvedWith("st_v1_token")}}
			useFakeAppApproval(t, svc)

			home, err := runAuth(t, "--qrcode")
			require.Error(t, err)
			assert.Equal(t, 1, ExitCode(err))
			assert.Zero(t, svc.polls)
			assert.NoDirExists(t, filepath.Join(home, model.COMMAND_BASE_STORAGE_FOLDER))
		})
	}
}

// init takes the flag too, and looks for room for the code before it writes anything.
func TestInitWithQRCodeNeedsATerminal(t *testing.T) {
	useQRTerminal(t, 0, 0, false)
	home := t.TempDir()
	t.Setenv("HOME", home)
	app := &cli.Command{Commands: []*cli.Command{InitCommand}}
	err := app.Run(context.Background(), []string{"shelltime", "init", "--qrcode"})
	require.ErrorContains(t, err, "--qrcode needs a terminal")
	assert.NoDirExists(t, filepath.Join(home, model.COMMAND_BASE_STORAGE_FOLDER))
}

// Asking for a code signs in anew where the saved sign-in still works, which init keeps otherwise,
// and one that isn't approved leaves the saved one alone.
func TestInitWithQRCodeReplacesTheSavedSignIn(t *testing.T) {
	useQRTerminal(t, 80, 24, true)
	it := setupInitTest(t)
	it.answer = setupAnswer("ada", "null")
	_, err := it.run(t, "--token", "st_v1_saved")
	require.NoError(t, err)

	useFakeAppApproval(t, &fakeAppApproval{ticket: testQRTicket, steps: []pollStep{statusStep(model.AppApprovalDenied)}})
	_, err = it.run(t, "--qrcode")
	require.ErrorIs(t, err, ErrAuthNotApproved)
	assert.Equal(t, "st_v1_saved", it.token(t))

	useFakeAppApproval(t, &fakeAppApproval{ticket: testQRTicket, steps: []pollStep{scannedWith("47"), approvedWith("st_v1_scanned")}})
	out, err := it.run(t, "--qrcode")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ Signed in as ada\n")
	assert.Equal(t, "st_v1_scanned", it.token(t))
}

// An address too long for the window, once the server named it.
func TestApplyTokenByQRCodeLargerCode(t *testing.T) {
	useQRTerminal(t, 80, 24, true)
	ticket := testQRTicket
	ticket.URL = "https://shelltime.internal.example.com/qr/abcdefghijklmnopqrstu"
	svc := &fakeAppApproval{ticket: ticket, steps: []pollStep{approvedWith("st_v1_token")}}
	useFakeAppApproval(t, svc)

	_, err := ApplyTokenByQRCode(context.Background(), model.ShellTimeConfig{})
	assert.ErrorContains(t, err, "too small")
	assert.Zero(t, svc.polls)
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestTerminalQRFits(t *testing.T) {
	code, err := newTerminalQR(testQRURL)
	require.NoError(t, err)
	require.Equal(t, 33, code.size(), "the production address keeps to version 4")
	require.LessOrEqual(t, code.columns()+qrIndent, qrMinColumns)

	rows := code.rows(newQRPalette(func(string) string { return "" }))
	// Blank line, code, blank line, two lines of text, the countdown
	assert.LessOrEqual(t, 1+len(rows)+1+2+1, qrMinRows)
	for _, row := range rows {
		assert.Len(t, []rune(sgr.ReplaceAllString(row, "")), code.columns())
		assert.True(t, strings.HasSuffix(row, "\x1b[0m"), "the colors end with the row")
	}
}

// readModules turns drawn rows back into modules: true for any color but the
// paper's. The mark's cells are nil.
func readModules(t *testing.T, rows []string, p qrPalette) [][]*bool {
	cell := regexp.MustCompile("\x1b\\[38;([0-9;]+);48;([0-9;]+)m|(.)")
	var modules [][]*bool
	for _, row := range rows {
		var top, bottom []*bool
		var fg, bg string
		for _, m := range cell.FindAllStringSubmatch(strings.TrimSuffix(row, "\x1b[0m"), -1) {
			switch {
			case m[1] != "":
				fg, bg = m[1], m[2]
			case m[3] == "▀":
				top, bottom = append(top, new(fg != p.paper)), append(bottom, new(bg != p.paper))
			default:
				require.Equal(t, p.mark, bg)
				top, bottom = append(top, nil), append(bottom, nil)
			}
		}
		modules = append(modules, top, bottom)
	}
	return modules
}

func TestTerminalQRDrawsTheCode(t *testing.T) {
	code, err := newTerminalQR(testQRURL)
	require.NoError(t, err)
	palette := newQRPalette(func(name string) string {
		return map[string]string{"COLORTERM": "truecolor"}[name]
	})
	drawn := readModules(t, code.rows(palette), palette)

	covered := 0
	for y, row := range drawn {
		for x, dark := range row {
			mx, my := x-qrQuiet, y-qrQuiet
			inside := mx >= 0 && my >= 0 && mx < code.size() && my < code.size()
			if !inside {
				require.NotNil(t, dark)
				assert.False(t, *dark, "the margin is white at %d,%d", x, y)
				continue
			}
			if mx >= 13 && mx <= 19 && my >= 13 && my <= 20 {
				covered++
				continue
			}
			require.NotNil(t, dark, "only the middle is covered, not %d,%d", mx, my)
			assert.Equal(t, code.modules[my][mx], *dark, "module %d,%d", mx, my)
		}
	}
	// Level Q recovers a quarter; stay far from it
	assert.Less(t, float64(covered)/float64(code.size()*code.size()), 0.06)
}

func TestQRPaletteWithoutColor(t *testing.T) {
	p := newQRPalette(func(name string) string {
		return map[string]string{"NO_COLOR": "1", "COLORTERM": "truecolor"}[name]
	})
	assert.Equal(t, [3]string{p.ink, p.ink, p.ink}, p.eyes)
	assert.NotEqual(t, p.ink, p.paper, "the code stays black on white")
}

func TestQRScreen(t *testing.T) {
	code, err := newTerminalQR(testQRURL)
	require.NoError(t, err)
	var out bytes.Buffer
	screen := &qrScreen{out: &out, columns: 80, expiresAt: time.Now().Add(292 * time.Second)}

	screen.showCode(code)
	text := sgr.ReplaceAllString(out.String(), "")
	assert.Contains(t, text, "Scan it with the ShellTime app on your iPhone or Android phone.")
	assert.Contains(t, text, "Waiting for a scan (expires in 4m52s)...")
	assert.Equal(t, strings.Count(out.String(), "\n"), screen.drawn)
	assert.False(t, screen.scanned)

	drawn := screen.drawn
	out.Reset()
	screen.showMatch("47")
	assert.True(t, strings.HasPrefix(out.String(), "\r\x1b["+strconv.Itoa(drawn)+"A\x1b[J"), "the number takes the code's place")
	text = sgr.ReplaceAllString(out.String(), "")
	assert.Contains(t, text, "│  4 7  │")
	assert.Contains(t, text, "Waiting for your approval (expires in 4m52s)...")
	assert.True(t, screen.scanned)
}

// In the smallest window everything fits, so the code's top stays on screen.
func TestQRScreenNarrow(t *testing.T) {
	code, err := newTerminalQR(testQRURL)
	require.NoError(t, err)
	var out bytes.Buffer
	screen := &qrScreen{out: &out, columns: qrMinColumns, expiresAt: time.Now().Add(5 * time.Minute)}
	screen.showCode(code)
	for line := range strings.Lines(sgr.ReplaceAllString(out.String(), "")) {
		assert.LessOrEqual(t, len([]rune(strings.TrimRight(line, "\n"))), qrMinColumns)
	}
	assert.Equal(t, strings.Count(out.String(), "\n"), screen.drawn)
	assert.LessOrEqual(t, screen.drawn+1, qrMinRows)

	lines := strings.Split(out.String(), "\r\x1b[K")
	assert.Less(t, len(sgr.ReplaceAllString(lines[len(lines)-1], "")), qrMinColumns, "the countdown never wraps")

	out.Reset()
	screen.showMatch("47")
	text := sgr.ReplaceAllString(out.String(), "")
	assert.Contains(t, text, "  Scanned. Check that your phone\n  shows the same code:\n")
	assert.Equal(t, 8, screen.drawn)
	assert.Equal(t, strings.Count(text, "\n"), screen.drawn, "no line wraps")
}

func TestQRScreenCountsDown(t *testing.T) {
	var out bytes.Buffer
	screen := &qrScreen{out: &out, columns: 80, waiting: "  Waiting", expiresAt: time.Now().Add(-time.Second)}
	var waits []time.Duration
	require.NoError(t, screen.sleep(noSleep(&waits))(context.Background(), 2500*time.Millisecond))
	assert.Equal(t, []time.Duration{time.Second, time.Second, 500 * time.Millisecond}, waits)
	assert.Equal(t, 3, strings.Count(out.String(), "expires in 0s"))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(t, screen.sleep(noSleep(&waits))(ctx, time.Second), context.Canceled)
}
