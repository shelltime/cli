package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/gookit/color"
	"github.com/malamtime/cli/model"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/term"
)

// The smallest window the code and the lines under it fit in.
const (
	qrMinColumns = 40
	qrMinRows    = 24
)

// qrTerminalSize is the size of the terminal stdout writes to; ok is false when
// it isn't one. Replaced in tests.
var qrTerminalSize = func() (columns, rows int, ok bool) {
	fd := int(os.Stdout.Fd())
	if !term.IsTerminal(fd) {
		return 0, 0, false
	}
	columns, rows, err := term.GetSize(fd)
	return columns, rows, err == nil
}

// checkQRTerminal says why the code can't be drawn, on stderr since stdout may
// be a file.
func checkQRTerminal() error {
	columns, rows, ok := qrTerminalSize()
	if !ok {
		fmt.Fprintln(os.Stderr, color.Red.Sprint(" ❌ --qrcode needs a terminal to draw in."))
		fmt.Fprintln(os.Stderr, "    Use --email to approve on your phone without a code.")
		return reported(errors.New("--qrcode needs a terminal"))
	}
	if columns < qrMinColumns || rows < qrMinRows {
		printQRWindowTooSmall(os.Stderr, qrMinColumns, qrMinRows)
		return reported(fmt.Errorf("the window is too small for a QR code: %dx%d", columns, rows))
	}
	return nil
}

func printQRWindowTooSmall(out io.Writer, columns, rows int) {
	fmt.Fprintln(out, color.Red.Sprint(" ❌ This window is too small for the code."))
	fmt.Fprintf(out, "    It needs %d columns and %d rows. Make the window\n", columns, rows)
	fmt.Fprintln(out, "    larger and run the command again, or run")
	fmt.Fprintln(out, "    `shelltime auth` to sign in with your browser.")
}

// ApplyTokenByQRCode shows a QR code for the ShellTime app of a signed-in phone
// to scan, then the number the phone shows too, and waits for the approval.
func ApplyTokenByQRCode(_ctx context.Context, config model.ShellTimeConfig) (string, error) {
	ctx, span := commandTracer.Start(_ctx, "qrCode", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	svc := newAppApprovalService(config)
	ticket, err := svc.RequestQR(ctx)
	if err != nil {
		reason := err.Error()
		if apiErr, ok := errors.AsType[*model.AppApprovalError](err); ok {
			reason = apiErr.Message
		}
		color.Red.Println(" ❌ Couldn't get a sign-in code: " + reason)
		color.Yellow.Println("Run `shelltime auth` without --qrcode to sign in with your browser instead.")
		return "", fmt.Errorf("%w: %w", ErrAuthNotApproved, err)
	}
	code, err := newTerminalQR(ticket.URL)
	if err != nil {
		return "", fmt.Errorf("failed to draw the sign-in code: %w", err)
	}
	columns, rows, _ := qrTerminalSize()
	// A self-hosted site's longer address makes a larger code
	needColumns, needRows := max(qrMinColumns, code.columns()+qrIndent), max(qrMinRows, code.lines()+5)
	if columns < needColumns || rows < needRows {
		printQRWindowTooSmall(os.Stdout, needColumns, needRows)
		return "", reported(errors.New("the window is too small for this QR code"))
	}

	screen := &qrScreen{
		out:       os.Stdout,
		columns:   columns,
		expiresAt: time.Now().Add(time.Duration(ticket.ExpiresIn) * time.Second),
	}
	screen.showCode(code)
	token, err := waitForAppApproval(ctx, svc, ticket, screen.sleep(appApprovalSleep), screen.showMatch)
	screen.clear()
	switch {
	case err == nil:
		fmt.Println("  Approved on your phone.")
		return token, nil
	case errors.Is(err, errAppApprovalDenied):
		color.Red.Println(" ❌ The sign-in request was denied on your phone.")
	case errors.Is(err, errAppApprovalExpired):
		if screen.scanned {
			color.Red.Println(" ❌ The request expired before it was approved.")
		} else {
			color.Red.Println(" ❌ The code expired before it was scanned.")
		}
		fmt.Println("    Run `shelltime auth --qrcode` for a new one.")
	default:
		color.Red.Println(" ❌ " + err.Error())
	}
	return "", reported(err)
}

// qrIndent is the margin left of the code.
const qrIndent = 2

// qrScreen is the part of the terminal the sign-in draws in: the code, then in
// its place the number to compare, each over a line that counts down.
type qrScreen struct {
	out       io.Writer
	columns   int
	expiresAt time.Time
	// drawn is how many terminal lines are above the status line
	drawn   int
	waiting string
	scanned bool
}

func (s *qrScreen) showCode(code terminalQR) {
	s.waiting = "  Waiting for a scan"
	margin := strings.Repeat(" ", qrIndent)
	lines := []string{""}
	for _, row := range code.rows(newQRPalette(os.Getenv)) {
		lines = append(lines, margin+row)
	}
	s.draw(lines, len(lines))
	text := []string{
		"",
		"  Scan it with the ShellTime app on your iPhone or Android phone.",
		"  In You, tap the scan button at the top.",
	}
	if s.wrapped(text) > len(text) {
		// In the smallest window two more lines would push the code's top out
		text = []string{
			"",
			"  Scan it with the ShellTime app: tap",
			"  the scan button at the top of You.",
		}
	}
	s.draw(text, len(text))
	s.status()
}

func (s *qrScreen) showMatch(code string) {
	s.clear()
	s.scanned = true
	s.waiting = "  Waiting for your approval"
	spaced := strings.Join(strings.Split(code, ""), " ")
	edge := strings.Repeat("─", len(spaced)+4)
	check := []string{"", "  Scanned. Check that your phone shows the same code:"}
	if s.wrapped(check) > len(check) {
		check = []string{"", "  Scanned. Check that your phone", "  shows the same code:"}
	}
	lines := append(check,
		"",
		"  ╭"+edge+"╮",
		"  │  "+spaced+"  │",
		"  ╰"+edge+"╯",
		"",
	)
	s.draw(lines, s.wrapped(lines))
	s.status()
}

func (s *qrScreen) draw(lines []string, height int) {
	for _, line := range lines {
		fmt.Fprintln(s.out, line)
	}
	s.drawn += height
}

// wrapped is how many terminal lines these take in a window this wide.
func (s *qrScreen) wrapped(lines []string) int {
	n := 0
	for _, line := range lines {
		n += max(1, (len([]rune(line))+s.columns-1)/s.columns)
	}
	return n
}

// status rewrites the last line. It never wraps, or the next one would leave a
// part of it behind.
func (s *qrScreen) status() {
	left := max(time.Until(s.expiresAt), 0).Round(time.Second)
	text := fmt.Sprintf("%s (expires in %s)...", s.waiting, left)
	if len(text) >= s.columns {
		text = s.waiting + "..."
	}
	fmt.Fprint(s.out, "\r\x1b[K"+color.Gray.Sprint(text))
}

// clear takes back everything drawn, so what follows starts where the code was.
func (s *qrScreen) clear() {
	fmt.Fprintf(s.out, "\r\x1b[%dA\x1b[J", max(s.drawn, 1))
	s.drawn = 0
}

// sleep waits like next, a second at a time, to keep the countdown going.
func (s *qrScreen) sleep(next func(context.Context, time.Duration) error) func(context.Context, time.Duration) error {
	return func(ctx context.Context, d time.Duration) error {
		for ; d > 0; d -= time.Second {
			if err := next(ctx, min(d, time.Second)); err != nil {
				return err
			}
			s.status()
		}
		return nil
	}
}
