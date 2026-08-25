package ui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/revdiff/app/annotation"
	"github.com/umputun/revdiff/app/diff"
)

// rowMathModel builds a model whose fixture exercises every term the row
// primitives have to account for: a wrapped diff line, a wrapped file-level
// annotation above all rows, a wrapped inline annotation injected below a line,
// and a collapsed-hidden removed line contributing zero rows.
func rowMathModel(t *testing.T) (Model, []int, map[string]bool) {
	t.Helper()

	longLine := strings.Repeat("wrapped content ", 12)
	lines := []diff.DiffLine{
		{NewNum: 1, Content: longLine, ChangeType: diff.ChangeContext},
		{OldNum: 2, Content: "removed", ChangeType: diff.ChangeRemove},
		{NewNum: 2, Content: "replacement", ChangeType: diff.ChangeAdd},
		{NewNum: 3, Content: "tail", ChangeType: diff.ChangeContext},
	}
	m := testModel([]string{"a.go"}, map[string][]diff.DiffLine{"a.go": lines})
	m.file.name = "a.go"
	m.file.lines = lines
	m.layout.width = 60
	m.layout.treeWidth = 20
	m.modes.wrap = true
	m.modes.collapsed.enabled = true
	m.modes.collapsed.expandedHunks = make(map[int]bool)
	m.store.Add(annotation.Annotation{
		File: "a.go", Line: 0, Comment: strings.Repeat("file note ", 12),
	})
	m.store.Add(annotation.Annotation{
		File: "a.go", Line: 1, Type: string(diff.ChangeContext),
		Comment: strings.Repeat("inline note ", 12),
	})

	hunks := m.findHunks()
	annotationSet := m.buildAnnotationSet()

	require.Greater(t, m.wrappedLineCount(0), 1, "fixture must wrap a diff line")
	require.Greater(t, m.fileAnnotationRows(), 1, "fixture must wrap the file annotation")
	require.Greater(t, m.wrappedAnnotationLineCount(m.annotationKey(1, string(diff.ChangeContext)), -1), 1,
		"fixture must wrap the inline annotation")
	require.Zero(t, m.hunkLineHeight(1, hunks, annotationSet), "fixture must contain a collapsed hidden line")

	return m, hunks, annotationSet
}

func TestModel_LineRowStartMatchesOffsetsIndex(t *testing.T) {
	m, hunks, annotationSet := rowMathModel(t)
	offsets := m.cursorVisualOffsets(hunks, annotationSet)

	for idx := range m.file.lines {
		assert.Equal(t, offsets[idx], m.lineRowStart(idx, hunks, annotationSet), "idx=%d", idx)
	}
}

func TestModel_LineRowStartPastLastLineIsTotalHeight(t *testing.T) {
	m, hunks, annotationSet := rowMathModel(t)

	total := m.fileAnnotationRows()
	for idx := range m.file.lines {
		total += m.hunkLineHeight(idx, hunks, annotationSet)
	}
	assert.Equal(t, total, m.lineRowStart(len(m.file.lines), hunks, annotationSet),
		"idx == len(lines) must report the full content height so a trailing span is a difference of starts")
}

func TestModel_RowSpanEqualsDifferenceOfStarts(t *testing.T) {
	m, hunks, annotationSet := rowMathModel(t)

	for from := range len(m.file.lines) + 1 {
		for to := from; to <= len(m.file.lines); to++ {
			want := m.lineRowStart(to, hunks, annotationSet) - m.lineRowStart(from, hunks, annotationSet)
			assert.Equal(t, want, m.rowSpan(from, to, hunks, annotationSet), "from=%d to=%d", from, to)
		}
	}
}

func TestModel_RowSpanClampsBounds(t *testing.T) {
	m, hunks, annotationSet := rowMathModel(t)
	full := m.rowSpan(0, len(m.file.lines), hunks, annotationSet)

	tests := []struct {
		name     string
		from, to int
		want     int
	}{
		{"negative from clamps to zero", -5, len(m.file.lines), full},
		{"to past end clamps to length", 0, len(m.file.lines) + 10, full},
		{"empty range", 2, 2, 0},
		{"inverted range", 3, 1, 0},
		{"both out of range", -5, len(m.file.lines) + 10, full},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, m.rowSpan(tt.from, tt.to, hunks, annotationSet))
		})
	}
}

func TestModel_FileAnnotationRowsZeroWithoutFileAnnotation(t *testing.T) {
	m := testModel([]string{"a.go"}, nil)
	m.file.name = "a.go"
	m.file.lines = []diff.DiffLine{{NewNum: 1, Content: "line", ChangeType: diff.ChangeContext}}

	assert.Zero(t, m.fileAnnotationRows(), "no file annotation contributes no rows")
	assert.Zero(t, m.lineRowStart(0, nil, nil), "first line starts at row 0 without a file annotation")

	m.store.Add(annotation.Annotation{File: "a.go", Line: 0, Comment: "note"})
	assert.Equal(t, 1, m.fileAnnotationRows())
	assert.Equal(t, 1, m.lineRowStart(0, nil, nil), "file annotation pushes every line down")
}

func TestModel_VisualRowToDiffLineInvertsLineRowStart(t *testing.T) {
	m, hunks, annotationSet := rowMathModel(t)

	for idx := range m.file.lines {
		if m.hunkLineHeight(idx, hunks, annotationSet) == 0 {
			continue // hidden line occupies no row, so no row maps back to it
		}
		got, onAnnotation := m.visualRowToDiffLine(m.lineRowStart(idx, hunks, annotationSet))
		assert.Equal(t, idx, got, "idx=%d", idx)
		assert.False(t, onAnnotation, "a line's start row is the diff row, never its annotation sub-row")
	}
}
