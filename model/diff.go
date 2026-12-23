package model

import (
	"bytes"
	"strings"
	"time"

	"github.com/pterm/pterm"
	"github.com/sergi/go-diff/diffmatchpatch"
)

// DiffMergeService defines the interface for diff and merge operations
type DiffMergeService interface {
	FindDiff(localContent, remoteContent string) []diffmatchpatch.Diff
	ApplyDiff(baseContent string, changes []diffmatchpatch.Diff) []byte
	PrettyPrint(diffs []diffmatchpatch.Diff) string
}

// diffMergeService implements the DiffMergeService interface
type diffMergeService struct{}

// NewDiffMergeService creates a new instance of DiffMergeService
func NewDiffMergeService() DiffMergeService {
	return &diffMergeService{}
}

// FindDiff returns the line-oriented changes that turn localContent into remoteContent.
//
// It used to get there through go-git: a blob per side, a packfile delta between them, the delta
// patched back onto the local blob (which gives remoteContent again) and go-git's line diff. The
// result is the same line diff, without go-git in the binary, and without the delta's header
// bytes, which leaked into the merged file when the local file was empty.
func (s *diffMergeService) FindDiff(localContent, remoteContent string) []diffmatchpatch.Diff {
	dmp := diffmatchpatch.New()
	// diffmatchpatch's default of a second can cut a large diff short under load
	dmp.DiffTimeout = time.Hour
	local, remote, lines := dmp.DiffLinesToRunes(localContent, remoteContent)
	return dmp.DiffCharsToLines(dmp.DiffMainRunes(local, remote, false), lines)
}

// ApplyDiff applies diff changes to produce the final merged content
func (s *diffMergeService) ApplyDiff(baseContent string, changes []diffmatchpatch.Diff) []byte {
	// Build result: start with base content bytes
	result := make([]byte, len(baseContent))
	copy(result, baseContent)

	// Track added content as bytes
	var additions [][]byte

	// Process the diff changes
	for _, change := range changes {
		switch change.Type {
		case diffmatchpatch.DiffInsert:
			// Collect additions as bytes
			additions = append(additions, []byte(change.Text))
		case diffmatchpatch.DiffDelete:
			// Skip deletions - we only want additions
			continue
		case diffmatchpatch.DiffEqual:
			// Skip unchanged parts
			continue
		}
	}

	// Append all additions to the base content
	if len(additions) > 0 {
		// Add newline if base doesn't end with one
		if len(result) > 0 && result[len(result)-1] != '\n' {
			result = append(result, '\n')
		}
		// Concatenate all additions using bytes.Join
		result = append(result, bytes.Join(additions, nil)...)
	}

	return result
}

// PrettyPrint renders the lines the diffs add, numbered, one per line.
func (s *diffMergeService) PrettyPrint(diffs []diffmatchpatch.Diff) string {
	var lines []string
	for _, diff := range diffs {
		if diff.Type != diffmatchpatch.DiffInsert || diff.Text == "" {
			continue
		}
		for line := range strings.SplitSeq(strings.TrimSuffix(diff.Text, "\n"), "\n") {
			number := pterm.FgCyan.Sprintf("%4d │ ", len(lines)+1)
			lines = append(lines, number+pterm.FgGreen.Sprint("+ "+line))
		}
	}
	if len(lines) == 0 {
		return "Nothing to add"
	}
	return strings.Join(lines, "\n")
}
