package model

import (
	"testing"

	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/stretchr/testify/assert"
)

func TestFindDiffAndApplyChanges(t *testing.T) {
	tests := []struct {
		name          string
		localContent  string
		remoteContent string
		finalContent  string
	}{
		{
			name:          "identical content",
			localContent:  "hello world",
			remoteContent: "hello world",
			finalContent:  "hello world",
		},
		{
			name:          "different content",
			localContent:  "hello world",
			remoteContent: "hello universe",
			finalContent:  "hello world\nhello universe",
		},
		{
			// The go-git delta's header bytes used to leak in here ("\r\r\n\nhello world")
			name:          "empty local content",
			localContent:  "",
			remoteContent: "\n\nhello world",
			finalContent:  "\n\nhello world",
		},
		{
			name:          "empty remote content",
			localContent:  "hello world",
			remoteContent: "",
			finalContent:  "hello world",
		},
		{
			name:          "both empty",
			localContent:  "",
			remoteContent: "",
			finalContent:  "",
		},
		{
			name:          "multiline content",
			localContent:  "line 1\nline 2\nline 3",
			remoteContent: "line 1\nmodified line 2\nline 3",
			finalContent:  "line 1\nline 2\nline 3\nmodified line 2\n",
		},
		{
			name:          "large content difference",
			localContent:  "short",
			remoteContent: "this is a much longer string with many more characters than the original",
			finalContent:  "short\nthis is a much longer string with many more characters than the original",
		},
		{
			name:          "control characters are kept",
			localContent:  "\x0cpage\n",
			remoteContent: "\x0cpage\nnext\x00\n",
			finalContent:  "\x0cpage\nnext\x00\n",
		},
	}

	s := NewDiffMergeService()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changes := s.FindDiff(tt.localContent, tt.remoteContent)
			assert.Equal(t, tt.finalContent, string(s.ApplyDiff(tt.localContent, changes)))
		})
	}
}

func TestFindDiffIsLineOriented(t *testing.T) {
	changes := NewDiffMergeService().FindDiff("a\nb\nc\n", "a\nB\nc\nd\n")
	assert.Equal(t, []diffmatchpatch.Diff{
		{Type: diffmatchpatch.DiffEqual, Text: "a\n"},
		{Type: diffmatchpatch.DiffDelete, Text: "b\n"},
		{Type: diffmatchpatch.DiffInsert, Text: "B\n"},
		{Type: diffmatchpatch.DiffEqual, Text: "c\n"},
		{Type: diffmatchpatch.DiffInsert, Text: "d\n"},
	}, changes)
}

func TestFindDiffWithSpecialCharacters(t *testing.T) {
	tests := []struct {
		name          string
		localContent  string
		remoteContent string
	}{
		{name: "unicode characters", localContent: "hello 🌍", remoteContent: "hello 🌎"},
		{name: "special characters", localContent: "hello\t\n\r", remoteContent: "hello\t\n\r\x00"},
		{name: "json content", localContent: `{"name": "test", "value": 123}`, remoteContent: `{"name": "test", "value": 456}`},
		{name: "binary-like content", localContent: "\x00\x01\x02\x03", remoteContent: "\x00\x01\x02\x04"},
	}

	s := NewDiffMergeService()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changes := s.FindDiff(tt.localContent, tt.remoteContent)
			assert.NotEmpty(t, changes)

			// Applying every change in order gives the remote content back
			var dst string
			for _, c := range changes {
				if c.Type != diffmatchpatch.DiffDelete {
					dst += c.Text
				}
			}
			assert.Equal(t, tt.remoteContent, dst)
		})
	}
}
