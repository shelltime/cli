package model

import (
	"testing"

	"github.com/pterm/pterm"
	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/stretchr/testify/assert"
)

func TestDiffMergeService_PrettyPrint(t *testing.T) {
	s := NewDiffMergeService()

	assert.Equal(t, "Nothing to add", s.PrettyPrint(nil))
	assert.Equal(t, "Nothing to add", s.PrettyPrint([]diffmatchpatch.Diff{
		{Type: diffmatchpatch.DiffEqual, Text: "unchanged"},
		{Type: diffmatchpatch.DiffDelete, Text: "gone"},
	}))

	// Only the added lines, numbered across the insertions; a blank one is a line too
	out := s.PrettyPrint([]diffmatchpatch.Diff{
		{Type: diffmatchpatch.DiffEqual, Text: "context\n"},
		{Type: diffmatchpatch.DiffInsert, Text: "one\n\ntwo\n"},
		{Type: diffmatchpatch.DiffDelete, Text: "gone\n"},
		{Type: diffmatchpatch.DiffInsert, Text: "no newline"},
	})
	assert.Equal(t, "   1 │ + one\n   2 │ + \n   3 │ + two\n   4 │ + no newline", pterm.RemoveColorFromString(out))
}
