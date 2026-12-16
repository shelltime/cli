package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/olekukonko/tablewriter"
	"github.com/stretchr/testify/assert"
)

// The tables are drawn the way tablewriter drew them with its defaults; this
// test draws each case both ways (tablewriter is only linked into the test).
// Tabs are left out: tablewriter took their width from the environment and
// .editorconfig, the table always uses 4 spaces. Emoji made of several code
// points are left out too, on purpose (TestTableMeasuresGraphemes).
func TestTableMatchesTablewriter(t *testing.T) {
	cases := []struct {
		name   string
		header []string
		rows   [][]string
	}{
		{"basic", []string{"ID", "COMMAND", "SHELL"}, [][]string{{"1", "git status", "bash"}, {"22", "ls", "zsh"}}},
		{"header words", []string{"DURATION(ms)", "START TIME", "LAST VALUE", "a_b", "v1.2", "camelCase", "x.y"}, [][]string{{"1", "2", "3", "4", "5", "6", "7"}}},
		{"odd centering", []string{"AB", "C"}, [][]string{{"abcde", "abcdef"}}},
		{"header wider", []string{"SESSIONS", "COUNT"}, [][]string{{"a", "1"}}},
		{"trim", []string{" KEY ", "VALUE"}, [][]string{{"  padded  ", "x"}}},
		{"multi-line", []string{"COMMAND", "SHELL"}, [][]string{{"echo a\necho bb", "bash"}, {"one", "two\nthree\nfour"}}},
		{"empty cells", []string{"A", "B", "C"}, [][]string{{"", "x", ""}, {"", "", ""}}},
		{"short row", []string{"A", "B", "C"}, [][]string{{"x"}}},
		{"no rows", []string{"NAME", "TYPE"}, nil},
		{"wide", []string{"NAME", "NOTE"}, [][]string{{"日本語", "测试"}, {"emoji 🎉", "ok"}}},
		{"ansi", []string{"A", "B"}, [][]string{{"\x1b[31mred\x1b[0m", "x"}}},
		{"ansi multi-line", []string{"A", "B"}, [][]string{{"\x1b[31mred\nmore\x1b[0m", "x"}}},
		{"hyperlink", []string{"A", "B"}, [][]string{{"\x1b]8;;https://x\x1b\\link\x1b]8;;\x07", "x"}}},
		{"unterminated escape", []string{"A", "B"}, [][]string{{"\x1b]8;;open", "\x1b[31"}}},
		{"carriage returns", []string{"A", "B"}, [][]string{{"a\r\nbb", "c\rd"}}},
		{"long cell", []string{"A", "B"}, [][]string{{strings.Repeat("word ", 60), "x"}}},
		{"header shorter than rows", []string{"A"}, [][]string{{"a", "b", "c"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var want, got bytes.Buffer
			tw := tablewriter.NewWriter(&want)
			tw.Header(c.header)
			for _, r := range c.rows {
				_ = tw.Append(r)
			}
			_ = tw.Render()

			tb := newTable(&got)
			tb.Header(c.header)
			for _, r := range c.rows {
				tb.Append(r)
			}
			tb.Render()
			assert.Equal(t, want.String(), got.String())
		})
	}
}

// tablewriter added up the width of every code point, so a flag, a skin tone
// or a ZWJ family took 4 to 6 columns in its sums and the cell's border came
// out too far right in a terminal, which draws each as one 2-column glyph.
// The table measures them as the terminal does.
func TestTableMeasuresGraphemes(t *testing.T) {
	for _, s := range []string{"🇺🇸", "👍🏽", "👨\u200d👩\u200d👧", "❤️"} {
		var got bytes.Buffer
		tb := newTable(&got)
		tb.Header([]string{"H"})
		tb.Append([]string{s})
		tb.Render()
		assert.Equal(t, "┌────┐\n│ H  │\n├────┤\n│ "+s+" │\n└────┘\n", got.String(), "%q", s)
	}
}
