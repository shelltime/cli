package commands

import (
	"fmt"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// qrQuiet is the white margin around the code, in modules.
const qrQuiet = 2

// terminalQR is a QR code to draw with half blocks: one character is one module
// wide and two high, so the code stays square.
type terminalQR struct {
	modules [][]bool
}

func newTerminalQR(content string) (terminalQR, error) {
	// High is error correction Q: a quarter of the code may be covered, which
	// the mark in the middle needs
	code, err := qrcode.New(content, qrcode.High)
	if err != nil {
		return terminalQR{}, err
	}
	code.DisableBorder = true
	return terminalQR{modules: code.Bitmap()}, nil
}

func (q terminalQR) size() int    { return len(q.modules) }
func (q terminalQR) columns() int { return q.size() + 2*qrQuiet }
func (q terminalQR) lines() int   { return (q.columns() + 1) / 2 }

// qrPalette holds the colors as the parameters of an SGR sequence, without the
// 38 or 48 that makes them the text's or the ground.
type qrPalette struct {
	paper, ink string
	// The centers of the three corner eyes, for the three things ShellTime
	// tracks: commands, agents, editors
	eyes [3]string
	// The mark in the middle
	mark, markInk string
}

// newQRPalette picks colors the terminal knows. Every color is set, the paper
// too: a code in the terminal's own colors is inverted on a dark one, which not
// every scanner reads.
func newQRPalette(getenv func(string) string) qrPalette {
	if getenv("NO_COLOR") != "" {
		return qrPalette{paper: "5;231", ink: "5;16", eyes: [3]string{"5;16", "5;16", "5;16"}, mark: "5;231", markInk: "5;16"}
	}
	if ct := getenv("COLORTERM"); ct == "truecolor" || ct == "24bit" {
		return qrPalette{
			paper:   "2;255;255;255",
			ink:     "2;11;18;32",
			eyes:    [3]string{"2;29;78;216", "2;180;83;9", "2;4;120;87"},
			mark:    "2;30;58;95",
			markInk: "2;147;197;253",
		}
	}
	// macOS Terminal, among others, has only these 256
	return qrPalette{paper: "5;231", ink: "5;16", eyes: [3]string{"5;26", "5;130", "5;29"}, mark: "5;17", markInk: "5;117"}
}

// rows draws the code, a string per terminal line.
func (q terminalQR) rows(p qrPalette) []string {
	n := q.size()
	middle := n / 2
	// The mark takes three lines and seven columns, on a white rim half a line
	// high above and below
	markTop, markLeft := (middle-3+qrQuiet+1)/2, middle-3+qrQuiet

	colorAt := func(x, y int) string {
		x, y = x-qrQuiet, y-qrQuiet
		if x < 0 || y < 0 || x >= n || y >= n || !q.modules[y][x] {
			return p.paper
		}
		if x >= middle-3 && x <= middle+3 && y >= middle-3 && y <= middle+4 {
			return p.paper
		}
		for i, eye := range [3][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
			if x >= eye[0]+2 && x < eye[0]+5 && y >= eye[1]+2 && y < eye[1]+5 {
				return p.eyes[i]
			}
		}
		return p.ink
	}

	rows := make([]string, 0, q.lines())
	for line := range q.lines() {
		var b strings.Builder
		last := ""
		put := func(fg, bg, text string) {
			if style := fmt.Sprintf("\x1b[38;%s;48;%sm", fg, bg); style != last {
				b.WriteString(style)
				last = style
			}
			b.WriteString(text)
		}
		for x := 0; x < q.columns(); x++ {
			if x == markLeft && line >= markTop && line < markTop+3 {
				text := "       "
				if line == markTop+1 {
					text = "  > •  "
				}
				put(p.markInk, p.mark, text)
				x += 6
				continue
			}
			top, bottom := colorAt(x, line*2), colorAt(x, line*2+1)
			put(top, bottom, "▀")
		}
		rows = append(rows, b.String()+"\x1b[0m")
	}
	return rows
}
