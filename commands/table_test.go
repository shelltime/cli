package commands

import (
	"bytes"
	"testing"

	"github.com/olekukonko/tablewriter"
	"github.com/stretchr/testify/assert"
)

// The tables are drawn the way tablewriter drew them with its defaults; this
// test draws each case both ways (tablewriter is only linked into the test).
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
