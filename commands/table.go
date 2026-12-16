package commands

import (
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// table draws rows in a box, the way the CLI's listings looked when they were
// drawn by tablewriter with its defaults: headers centered, split at
// camelCase, upper-cased; cells left aligned, trimmed, one line per line of
// text. Widths are measured per grapheme cluster, as a terminal draws them
// (tablewriter added up code points, so flags and ZWJ emoji came out too wide).
// It replaces tablewriter, whose package init alone was ~40% of the
// startup cost the Dec 2026 upgrade added to every `shelltime track`.
type table struct {
	w      io.Writer
	header []string
	rows   [][]string
}

func newTable(w io.Writer) *table { return &table{w: w} }

func (t *table) Header(cells []string) { t.header = cells }

func (t *table) Append(cells []string) { t.rows = append(t.rows, cells) }

// tableTab is what a tab in a cell turns into.
const tableTab = "    "

// tableWidth is how many columns s takes in a terminal, leaving out the
// escape sequences tablewriter left out: CSI (ESC [ params final, colors)
// and OSC (ESC ] … BEL or ESC \, hyperlinks).
func tableWidth(s string) int {
	if strings.IndexByte(s, 0x1b) < 0 {
		return runewidth.StringWidth(s)
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if n := tableEscapeLen(s[i:]); n > 0 {
			i += n - 1
			continue
		}
		b.WriteByte(s[i])
	}
	return runewidth.StringWidth(b.String())
}

// tableEscapeLen is the length of the CSI or OSC sequence s starts with, or 0.
func tableEscapeLen(s string) int {
	if len(s) < 2 || s[0] != 0x1b {
		return 0
	}
	switch s[1] {
	case '[':
		j := 2
		for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
			j++
		}
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
			j++
		}
		if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1
		}
	case ']':
		for j := 2; j < len(s); j++ {
			switch {
			case s[j] == 0x07:
				return j + 1
			case s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\':
				return j + 2
			case s[j] == '\n':
				return 0
			}
		}
	}
	return 0
}

func tableLines(cell string, header bool) []string {
	cell = strings.TrimSpace(cell)
	cell = strings.ReplaceAll(cell, "\t", tableTab)
	if header {
		cell = tableTitle(strings.Join(splitCamelCase(cell), " "))
	}
	return strings.Split(cell, "\n")
}

func (t *table) Render() {
	cols := len(t.header)
	for _, r := range t.rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return
	}
	lines := func(cells []string, header bool) [][]string {
		out := make([][]string, cols)
		for i := range out {
			c := ""
			if i < len(cells) {
				c = cells[i]
			}
			out[i] = tableLines(c, header)
		}
		return out
	}
	var head [][]string
	if len(t.header) > 0 {
		head = lines(t.header, true)
	}
	body := make([][][]string, len(t.rows))
	for i, r := range t.rows {
		body[i] = lines(r, false)
	}

	widths := make([]int, cols)
	measure := func(row [][]string) {
		for i, cell := range row {
			for _, l := range cell {
				widths[i] = max(widths[i], tableWidth(l))
			}
		}
	}
	if head != nil {
		measure(head)
	}
	for _, r := range body {
		measure(r)
	}

	var b strings.Builder
	rule := func(left, mid, right string) {
		b.WriteString(left)
		for i, w := range widths {
			if i > 0 {
				b.WriteString(mid)
			}
			b.WriteString(strings.Repeat("─", w+2))
		}
		b.WriteString(right)
		b.WriteByte('\n')
	}
	row := func(cells [][]string, center bool) {
		height := 1
		for _, c := range cells {
			height = max(height, len(c))
		}
		for l := range height {
			b.WriteString("│")
			for i, c := range cells {
				s := ""
				if l < len(c) {
					s = c[l]
				}
				gap := widths[i] - tableWidth(s)
				left := 0
				if center {
					left = gap / 2
				}
				b.WriteByte(' ')
				b.WriteString(strings.Repeat(" ", left))
				b.WriteString(s)
				b.WriteString(strings.Repeat(" ", gap-left))
				b.WriteString(" │")
			}
			b.WriteByte('\n')
		}
	}

	rule("┌", "┬", "┐")
	if head != nil {
		row(head, true)
		if len(body) > 0 {
			rule("├", "┼", "┤")
		}
	}
	for _, r := range body {
		row(r, false)
	}
	rule("└", "┴", "┘")
	_, _ = io.WriteString(t.w, b.String())
}

// tableTitle is how a header is shown: `_` and most dots become spaces,
// trimmed, upper-cased.
func tableTitle(name string) string {
	orig := len(name)
	rs := []rune(name)
	numOrSpace := func(r rune) bool { return unicode.IsDigit(r) || unicode.IsSpace(r) }
	for i, r := range rs {
		switch r {
		case '_':
			rs[i] = ' '
		case '.':
			if (i != 0 && !numOrSpace(rs[i-1])) || (i != len(rs)-1 && !numOrSpace(rs[i+1])) {
				rs[i] = ' '
			}
		}
	}
	name = strings.TrimSpace(string(rs))
	if name == "" && orig > 0 {
		name = " "
	}
	return strings.ToUpper(name)
}

// splitCamelCase splits a header into its words at changes between lower
// case, upper case, digits and anything else ("DURATION(ms)" is
// "DURATION", "(", "ms", ")"), dropping blank and `_` parts.
func splitCamelCase(src string) []string {
	if !utf8.ValidString(src) {
		return []string{src}
	}
	var groups [][]rune
	last := 0
	for _, r := range src {
		class := 4
		switch {
		case unicode.IsLower(r):
			class = 1
		case unicode.IsUpper(r):
			class = 2
		case unicode.IsDigit(r):
			class = 3
		}
		if class == last {
			groups[len(groups)-1] = append(groups[len(groups)-1], r)
		} else {
			groups = append(groups, []rune{r})
		}
		last = class
	}
	for i := 0; i < len(groups)-1; i++ {
		if unicode.IsUpper(groups[i][0]) && unicode.IsLower(groups[i+1][0]) {
			groups[i+1] = append([]rune{groups[i][len(groups[i])-1]}, groups[i+1]...)
			groups[i] = groups[i][:len(groups[i])-1]
		}
	}
	out := []string{}
	for _, g := range groups {
		s := string(g)
		if len(g) > 0 && strings.TrimSpace(s) != "" && s != "_" {
			out = append(out, s)
		}
	}
	return out
}
