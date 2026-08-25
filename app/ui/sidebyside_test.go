package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/revdiff/app/annotation"
	"github.com/umputun/revdiff/app/diff"
)

func TestBuildSideBySideRows(t *testing.T) {
	ctx := func(n int) diff.DiffLine {
		return diff.DiffLine{OldNum: n, NewNum: n, Content: "ctx", ChangeType: diff.ChangeContext}
	}
	del := func(n int) diff.DiffLine {
		return diff.DiffLine{OldNum: n, Content: "del", ChangeType: diff.ChangeRemove}
	}
	add := func(n int) diff.DiffLine {
		return diff.DiffLine{NewNum: n, Content: "add", ChangeType: diff.ChangeAdd}
	}
	divider := diff.DiffLine{Content: "⋯ 3 lines ⋯", ChangeType: diff.ChangeDivider}

	tests := []struct {
		name  string
		lines []diff.DiffLine
		rows  []sideBySideRow
	}{
		{
			name:  "empty diff has no rows",
			lines: nil,
			rows:  nil,
		},
		{
			name:  "context lines occupy both halves",
			lines: []diff.DiffLine{ctx(1), ctx(2)},
			rows:  []sideBySideRow{{oldIdx: 0, newIdx: 0}, {oldIdx: 1, newIdx: 1}},
		},
		{
			name:  "divider spans both halves",
			lines: []diff.DiffLine{divider, ctx(4)},
			rows:  []sideBySideRow{{oldIdx: 0, newIdx: 0}, {oldIdx: 1, newIdx: 1}},
		},
		{
			name:  "equal run pairs positionally",
			lines: []diff.DiffLine{del(1), del(2), add(1), add(2)},
			rows:  []sideBySideRow{{oldIdx: 0, newIdx: 2}, {oldIdx: 1, newIdx: 3}},
		},
		{
			name:  "more adds than removes fills the left half",
			lines: []diff.DiffLine{del(1), del(2), add(1), add(2), add(3)},
			rows: []sideBySideRow{
				{oldIdx: 0, newIdx: 2}, {oldIdx: 1, newIdx: 3}, {oldIdx: sideBySideFiller, newIdx: 4},
			},
		},
		{
			name:  "more removes than adds fills the right half",
			lines: []diff.DiffLine{del(1), del(2), del(3), add(1)},
			rows: []sideBySideRow{
				{oldIdx: 0, newIdx: 3}, {oldIdx: 1, newIdx: sideBySideFiller}, {oldIdx: 2, newIdx: sideBySideFiller},
			},
		},
		{
			name:  "pure addition has no left side",
			lines: []diff.DiffLine{add(1), add(2)},
			rows:  []sideBySideRow{{oldIdx: sideBySideFiller, newIdx: 0}, {oldIdx: sideBySideFiller, newIdx: 1}},
		},
		{
			name:  "pure deletion has no right side",
			lines: []diff.DiffLine{del(1), del(2)},
			rows:  []sideBySideRow{{oldIdx: 0, newIdx: sideBySideFiller}, {oldIdx: 1, newIdx: sideBySideFiller}},
		},
		{
			name:  "interleaved run still pairs by position within the run",
			lines: []diff.DiffLine{del(1), add(1), del(2), add(2)},
			rows:  []sideBySideRow{{oldIdx: 0, newIdx: 1}, {oldIdx: 2, newIdx: 3}},
		},
		{
			name:  "context between runs splits them",
			lines: []diff.DiffLine{del(1), add(1), ctx(2), del(3), add(3)},
			rows: []sideBySideRow{
				{oldIdx: 0, newIdx: 1}, {oldIdx: 2, newIdx: 2}, {oldIdx: 3, newIdx: 4},
			},
		},
		{
			name:  "worked example from the design notes",
			lines: []diff.DiffLine{ctx(12), del(13), del(14), add(13), add(14), add(15), ctx(15)},
			rows: []sideBySideRow{
				{oldIdx: 0, newIdx: 0},
				{oldIdx: 1, newIdx: 3},
				{oldIdx: 2, newIdx: 4},
				{oldIdx: sideBySideFiller, newIdx: 5},
				{oldIdx: 6, newIdx: 6},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, rowOfLine := buildSideBySideRows(tt.lines)
			assert.Equal(t, tt.rows, rows)

			require.Len(t, rowOfLine, len(tt.lines), "every diff line must map to a row")
			for idx := range tt.lines {
				r := rowOfLine[idx]
				require.Less(t, r, len(rows), "line %d maps outside the row table", idx)
				assert.True(t, rows[r].oldIdx == idx || rows[r].newIdx == idx,
					"line %d maps to row %d, which does not hold it", idx, r)
			}
		})
	}
}

func TestBuildSideBySideRowsKeepsLineOrderWithinHalves(t *testing.T) {
	// a crossing pair would be impossible to render: one of the two halves would
	// have to print its lines out of order to keep both on one row
	lines := []diff.DiffLine{
		{OldNum: 1, Content: "aaa", ChangeType: diff.ChangeRemove},
		{OldNum: 2, Content: "bbb", ChangeType: diff.ChangeRemove},
		{OldNum: 3, Content: "ccc", ChangeType: diff.ChangeRemove},
		{NewNum: 1, Content: "ccc changed", ChangeType: diff.ChangeAdd},
		{NewNum: 2, Content: "aaa changed", ChangeType: diff.ChangeAdd},
	}
	rows, _ := buildSideBySideRows(lines)

	prevOld, prevNew := -1, -1
	for r, row := range rows {
		if row.oldIdx != sideBySideFiller {
			assert.Greater(t, row.oldIdx, prevOld, "left half goes backwards at row %d", r)
			prevOld = row.oldIdx
		}
		if row.newIdx != sideBySideFiller {
			assert.Greater(t, row.newIdx, prevNew, "right half goes backwards at row %d", r)
			prevNew = row.newIdx
		}
	}
}

// sideBySideModel builds a model with side-by-side active over the design-notes hunk:
// one context line, a 2-remove/3-add run (two paired rows plus one left-filler
// row), and a trailing context line.
func sideBySideModel(t *testing.T) Model {
	t.Helper()

	lines := []diff.DiffLine{
		{OldNum: 12, NewNum: 12, Content: "func parse(s string) error {", ChangeType: diff.ChangeContext},
		{OldNum: 13, Content: "\tif s == \"\" {", ChangeType: diff.ChangeRemove},
		{OldNum: 14, Content: "\t\treturn errEmpty", ChangeType: diff.ChangeRemove},
		{NewNum: 13, Content: "\tif len(s) == 0 {", ChangeType: diff.ChangeAdd},
		{NewNum: 14, Content: "\t\treturn fmt.Errorf(\"empty\")", ChangeType: diff.ChangeAdd},
		{NewNum: 15, Content: "\t}", ChangeType: diff.ChangeAdd},
		{OldNum: 15, NewNum: 16, Content: "\treturn nil", ChangeType: diff.ChangeContext},
	}
	m := testModel([]string{"a.go"}, map[string][]diff.DiffLine{"a.go": lines})
	m.file.name = "a.go"
	m.file.lines = lines
	m.layout.width = 160
	m.layout.treeWidth = 0
	m.modes.sideBySide = true
	m.rebuildSideBySideRows()

	require.True(t, m.sideBySideActive(), "fixture must have side-by-side active")
	require.Len(t, m.sideBySide.rows, 5)
	return m
}

func TestModel_SideBySideActiveGates(t *testing.T) {
	tests := []struct {
		name  string
		setup func(m *Model)
		want  bool
	}{
		{"enabled with rows", func(*Model) {}, true},
		{"toggle off", func(m *Model) { m.modes.sideBySide = false }, false},
		{"wrap wins", func(m *Model) { m.modes.wrap = true }, false},
		{"collapsed wins", func(m *Model) { m.modes.collapsed.enabled = true }, false},
		{"no change lines", func(m *Model) { m.sideBySide.hasChanges = false }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := sideBySideModel(t)
			tt.setup(&m)
			assert.Equal(t, tt.want, m.sideBySideActive())
		})
	}
}

func TestModel_SideBySidePairedLinesShareARowStart(t *testing.T) {
	m := sideBySideModel(t)
	annotationSet := m.buildAnnotationSet()

	starts := make([]int, len(m.file.lines))
	for idx := range m.file.lines {
		starts[idx] = m.lineRowStart(idx, nil, annotationSet)
	}

	assert.Equal(t, []int{0, 1, 2, 1, 2, 3, 4}, starts,
		"paired remove/add lines start on the same row; the unpaired add takes its own")
	assert.Equal(t, 5, m.lineRowStart(len(m.file.lines), nil, annotationSet),
		"past the last line reports the total row count")
}

func TestModel_SideBySideRowSpanDoesNotDoubleCountPairedRows(t *testing.T) {
	m := sideBySideModel(t)
	annotationSet := m.buildAnnotationSet()

	// the change run covers lines 1..5 and renders as three rows. summing the
	// lines' own heights would give five, which is the bug the primitive prevents.
	assert.Equal(t, 3, m.rowSpan(1, 6, nil, annotationSet))

	naive := 0
	for idx := 1; idx < 6; idx++ {
		naive += m.hunkLineHeight(idx, nil, annotationSet)
	}
	assert.Equal(t, 5, naive, "guard: a local sum of per-line heights is what must not be used")

	for from := range len(m.file.lines) + 1 {
		for to := from; to <= len(m.file.lines); to++ {
			want := m.lineRowStart(to, nil, annotationSet) - m.lineRowStart(from, nil, annotationSet)
			assert.Equal(t, want, m.rowSpan(from, to, nil, annotationSet), "from=%d to=%d", from, to)
		}
	}
}

func TestModel_SideBySideAnnotationHeights(t *testing.T) {
	t.Run("annotation on one side lifts the whole row", func(t *testing.T) {
		m := sideBySideModel(t)
		m.store.Add(annotation.Annotation{
			File: "a.go", Line: 14, Type: string(diff.ChangeRemove), Comment: "why not wrap?",
		})
		annotationSet := m.buildAnnotationSet()

		assert.Equal(t, 2, m.hunkLineHeight(2, nil, annotationSet), "annotated remove: row + its block")
		assert.Equal(t, 2, m.hunkLineHeight(4, nil, annotationSet),
			"the add sharing that row reports the same height, so keeping it visible keeps the block visible")
		assert.Equal(t, []int{0, 1, 2, 1, 2, 4, 5}, rowStartsOf(m, annotationSet),
			"rows below the annotated one shift down by exactly one block")
	})

	t.Run("annotations on both sides stack under the shared row", func(t *testing.T) {
		m := sideBySideModel(t)
		m.store.Add(annotation.Annotation{
			File: "a.go", Line: 14, Type: string(diff.ChangeRemove), Comment: "old side",
		})
		m.store.Add(annotation.Annotation{
			File: "a.go", Line: 14, Type: string(diff.ChangeAdd), Comment: "new side",
		})
		annotationSet := m.buildAnnotationSet()

		assert.Equal(t, 3, m.hunkLineHeight(2, nil, annotationSet), "row plus both blocks")
		assert.Equal(t, 3, m.hunkLineHeight(4, nil, annotationSet), "same total from the other side")
		assert.Equal(t, 1, m.sideBySideAnnotationRowOffset(2, annotationSet),
			"the left half's block renders directly under the row")
		assert.Equal(t, 2, m.sideBySideAnnotationRowOffset(4, annotationSet),
			"the right half's block renders after the left half's")
	})
}

// rowStartsOf collects lineRowStart for every diff line, for table comparisons.
func rowStartsOf(m Model, annotationSet map[string]bool) []int {
	starts := make([]int, len(m.file.lines))
	for idx := range m.file.lines {
		starts[idx] = m.lineRowStart(idx, nil, annotationSet)
	}
	return starts
}

func TestModel_SideBySideLineAtRowInvertsRowStart(t *testing.T) {
	m := sideBySideModel(t)
	m.store.Add(annotation.Annotation{
		File: "a.go", Line: 14, Type: string(diff.ChangeRemove), Comment: "old side",
	})
	m.store.Add(annotation.Annotation{
		File: "a.go", Line: 14, Type: string(diff.ChangeAdd), Comment: "new side",
	})
	annotationSet := m.buildAnnotationSet()

	tests := []struct {
		name        string
		row         int
		side        sideBySideHalf
		wantIdx     int
		wantOnAnnot bool
	}{
		{name: "context row, left side", row: 0, side: sideBySideOld, wantIdx: 0},
		{name: "context row, right side", row: 0, side: sideBySideNew, wantIdx: 0},
		{name: "paired row picks the remove on the left", row: 1, side: sideBySideOld, wantIdx: 1},
		{name: "paired row picks the add on the right", row: 1, side: sideBySideNew, wantIdx: 3},
		{name: "annotated row, left side", row: 2, side: sideBySideOld, wantIdx: 2},
		{name: "annotated row, right side", row: 2, side: sideBySideNew, wantIdx: 4},
		{name: "first annotation sub-row belongs to the left half", row: 3, side: sideBySideNew, wantIdx: 2, wantOnAnnot: true},
		{name: "second annotation sub-row belongs to the right half", row: 4, side: sideBySideOld, wantIdx: 4, wantOnAnnot: true},
		{name: "filler row falls back to the rendered half", row: 5, side: sideBySideOld, wantIdx: 5},
		{name: "trailing context row", row: 6, side: sideBySideNew, wantIdx: 6},
		{name: "row past the end clamps to the last row", row: 99, side: sideBySideOld, wantIdx: 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, onAnnotation := m.sideBySideLineAtRow(tt.row, tt.side, annotationSet)
			assert.Equal(t, tt.wantIdx, idx)
			assert.Equal(t, tt.wantOnAnnot, onAnnotation)
		})
	}

	t.Run("every line's start row maps back to that line", func(t *testing.T) {
		for idx := range m.file.lines {
			side := m.sideBySideHalfOf(idx)
			got, onAnnotation := m.sideBySideLineAtRow(m.lineRowStart(idx, nil, annotationSet), side, annotationSet)
			assert.Equal(t, idx, got, "idx=%d", idx)
			assert.False(t, onAnnotation, "a row start is the diff row, never an annotation sub-row")
		}
	})
}

func TestModel_SideBySideSideOf(t *testing.T) {
	m := sideBySideModel(t)

	assert.Equal(t, sideBySideOld, m.sideBySideHalfOf(0), "context line reports the left half")
	assert.Equal(t, sideBySideOld, m.sideBySideHalfOf(1), "removed line is on the left")
	assert.Equal(t, sideBySideNew, m.sideBySideHalfOf(3), "added line is on the right")
	assert.Equal(t, sideBySideNew, m.sideBySideHalfOf(5), "unpaired add is on the right")
	assert.Equal(t, sideBySideOld, m.sideBySideHalfOf(99), "out of range falls back to the left")
}

func TestModel_RebuildSideBySideRowsFollowsFileLines(t *testing.T) {
	m := sideBySideModel(t)
	require.Len(t, m.sideBySide.rows, 5)

	m.file.lines = []diff.DiffLine{{NewNum: 1, Content: "only", ChangeType: diff.ChangeContext}}
	m.rebuildSideBySideRows()
	assert.Len(t, m.sideBySide.rows, 1, "row table must follow the lines it indexes")
	assert.Equal(t, sideBySideOld, m.sideBySide.stickySide, "a fresh file starts on the left half")
	assert.False(t, m.sideBySideActive(), "a context-only file stays unified even with the mode on")

	m.file.lines = nil
	m.rebuildSideBySideRows()
	assert.Empty(t, m.sideBySide.rows)
	assert.False(t, m.sideBySideActive(), "an empty file cannot be split")
}

func TestModel_ToggleSideBySide(t *testing.T) {
	t.Run("turns the split on and off", func(t *testing.T) {
		m := sideBySideModel(t)
		m.modes.sideBySide = false
		m.layout.focus = paneDiff

		m.toggleSideBySide()
		assert.True(t, m.sideBySideActive())
		assert.Empty(t, m.sideBySide.hint)

		m.toggleSideBySide()
		assert.False(t, m.sideBySideActive())
	})

	t.Run("refuses when the terminal is too narrow", func(t *testing.T) {
		m := sideBySideModel(t)
		m.modes.sideBySide = false
		m.layout.focus = paneDiff
		m.layout.width = sideBySideMinPaneWidth - 1

		m.toggleSideBySide()
		assert.False(t, m.modes.sideBySide, "mode stays off")
		assert.Contains(t, m.sideBySide.hint, "column")
	})

	t.Run("refuses while wrap is on", func(t *testing.T) {
		m := sideBySideModel(t)
		m.modes.sideBySide = false
		m.layout.focus = paneDiff
		m.modes.wrap = true

		m.toggleSideBySide()
		assert.False(t, m.modes.sideBySide)
		assert.Contains(t, m.sideBySide.hint, "wrap")
	})

	t.Run("refuses while collapsed is on", func(t *testing.T) {
		m := sideBySideModel(t)
		m.modes.sideBySide = false
		m.layout.focus = paneDiff
		m.modes.collapsed.enabled = true

		m.toggleSideBySide()
		assert.False(t, m.modes.sideBySide)
		assert.Contains(t, m.sideBySide.hint, "collapsed")
	})

	t.Run("turning it off is never refused", func(t *testing.T) {
		// a narrow resize while the split is on must not trap the user in it
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.layout.width = sideBySideMinPaneWidth - 1

		m.toggleSideBySide()
		assert.False(t, m.modes.sideBySide)
		assert.Empty(t, m.sideBySide.hint)
	})

	t.Run("works with the tree pane focused", func(t *testing.T) {
		// a multi-file review opens with the tree focused, which is exactly when a
		// reviewer reaches for the split; requiring a Tab first read as a dead key
		m := sideBySideModel(t)
		m.modes.sideBySide = false
		m.layout.focus = paneTree

		m.toggleSideBySide()
		assert.True(t, m.sideBySideActive())
	})

	t.Run("no-op with no file loaded", func(t *testing.T) {
		m := sideBySideModel(t)
		m.modes.sideBySide = false
		m.file.name = ""

		m.toggleSideBySide()
		assert.False(t, m.modes.sideBySide)
	})
}

// TestModel_ToggleSideBySideViaKey drives the toggle through the key dispatcher
// rather than calling the method. The method-level tests above all passed while
// the action was missing from dispatchAction's case list, so the key did nothing
// in either pane — the whole feature was unreachable and every test was green.
func TestModel_ToggleSideBySideViaKey(t *testing.T) {
	for _, focus := range []pane{paneDiff, paneTree} {
		t.Run(fmt.Sprintf("focus=%v", focus), func(t *testing.T) {
			m := sideBySideModel(t)
			m.modes.sideBySide = false
			m.layout.focus = focus

			res, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'\\'}})
			on := res.(Model)
			require.True(t, on.sideBySideActive(), "backslash must turn the split on")

			res, _ = on.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'\\'}})
			assert.False(t, res.(Model).sideBySideActive(), "and off again")
		})
	}
}

func TestModel_SideBySideDroppedByConflictingModes(t *testing.T) {
	t.Run("wrap drops it and says so", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		require.True(t, m.sideBySideActive())

		m.toggleWrapMode()
		assert.False(t, m.modes.sideBySide, "flag cleared, not merely masked by the gate")
		assert.Contains(t, m.sideBySide.hint, "wrap")

		m.toggleWrapMode()
		assert.False(t, m.modes.sideBySide, "turning wrap back off must not resurrect the split")
	})

	t.Run("collapsed drops it and says so", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff

		m.toggleCollapsedMode()
		assert.False(t, m.modes.sideBySide)
		assert.Contains(t, m.sideBySide.hint, "collapsed")
	})

	t.Run("unrelated toggles leave it alone", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff

		m.toggleLineNumbers()
		assert.True(t, m.sideBySideActive())
		assert.Empty(t, m.sideBySide.hint)
	})
}

func TestModel_SideBySideRowsKeepConstantWidth(t *testing.T) {
	// applyHorizontalScroll draws its `»` marker one column past the width it was
	// given, which in the unified layout lands in the pane's right padding. The left
	// half has the separator there instead, so without a reserved column only the
	// overflowing rows came out a column wide and the separator jumped right on them.
	long := strings.Repeat("long content that overflows the half ", 6)

	tests := []struct {
		name  string
		lines []diff.DiffLine
	}{
		{"overflow on the left half only", []diff.DiffLine{
			{OldNum: 1, NewNum: 1, Content: "ctx", ChangeType: diff.ChangeContext},
			{OldNum: 2, Content: long, ChangeType: diff.ChangeRemove},
			{NewNum: 2, Content: "short", ChangeType: diff.ChangeAdd},
		}},
		{"overflow on the right half only", []diff.DiffLine{
			{OldNum: 1, NewNum: 1, Content: "ctx", ChangeType: diff.ChangeContext},
			{OldNum: 2, Content: "short", ChangeType: diff.ChangeRemove},
			{NewNum: 2, Content: long, ChangeType: diff.ChangeAdd},
		}},
		{"overflow on both halves", []diff.DiffLine{
			{OldNum: 1, NewNum: 1, Content: "ctx", ChangeType: diff.ChangeContext},
			{OldNum: 2, Content: long, ChangeType: diff.ChangeRemove},
			{NewNum: 2, Content: long + "!", ChangeType: diff.ChangeAdd},
		}},
		{"overflowing context line shows in both halves", []diff.DiffLine{
			{OldNum: 1, NewNum: 1, Content: long, ChangeType: diff.ChangeContext},
			{OldNum: 2, Content: "old", ChangeType: diff.ChangeRemove},
			{NewNum: 2, Content: "new", ChangeType: diff.ChangeAdd},
		}},
		{"filler half beside an overflowing one", []diff.DiffLine{
			{OldNum: 1, NewNum: 1, Content: "ctx", ChangeType: diff.ChangeContext},
			{NewNum: 2, Content: long, ChangeType: diff.ChangeAdd},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, lineNumbers := range []bool{false, true} {
				m := sideBySideModel(t)
				m.modes.lineNumbers = lineNumbers
				m.file.lines = tt.lines
				m.file.highlighted = nil
				m.rebuildSideBySideRows()
				m.invalidateRenderCaches()

				rows := strings.Split(strings.TrimRight(ansi.Strip(m.renderDiff()), "\n"), "\n")
				require.Len(t, rows, len(m.sideBySide.rows))

				want := separatorColumn(t, rows[0])
				for i, row := range rows {
					assert.Equal(t, want, separatorColumn(t, row),
						"row %d separator moved (lineNumbers=%v)", i, lineNumbers)
				}
			}
		})
	}
}

// separatorColumn returns the display column the side-by-side separator sits in.
// Measured as a width, never a byte offset: the halves carry multi-byte runes, so
// two rows with the separator in the same column have it at different offsets.
func separatorColumn(t *testing.T, row string) int {
	t.Helper()
	at := strings.Index(row, "│")
	require.GreaterOrEqual(t, at, 0, "row has no separator: %q", row)
	return lipgloss.Width(row[:at])
}

func TestModel_SideBySideStartupValidation(t *testing.T) {
	// --side-by-side is validated on the first WindowSizeMsg — the earliest point
	// the width is known — and drops with a hint, never silently
	size := func(w int) tea.Msg { return tea.WindowSizeMsg{Width: w, Height: 30} }

	tests := []struct {
		name     string
		width    int
		setup    func(m *Model)
		wantOn   bool
		wantHint string
	}{
		{"wide terminal keeps the flag", 150, func(*Model) {}, true, ""},
		{"narrow terminal drops with a hint", sideBySideMinPaneWidth - 1, func(*Model) {}, false, "column"},
		{"wrap conflict drops with a hint", 150, func(m *Model) { m.modes.wrap = true }, false, "wrap"},
		{"collapsed conflict drops with a hint", 150, func(m *Model) { m.modes.collapsed.enabled = true }, false, "collapsed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := sideBySideModel(t)
			m.ready = false
			tt.setup(&m)

			res, _ := m.Update(size(tt.width))
			got := res.(Model)
			assert.Equal(t, tt.wantOn, got.modes.sideBySide)
			if tt.wantHint != "" {
				assert.Contains(t, got.sideBySide.hint, tt.wantHint)
			}

			// a later resize must not re-validate: mid-session narrowing is the
			// user's business, and the toggle already refuses to turn the mode on
			res, _ = got.Update(size(150))
			assert.Equal(t, tt.wantOn, res.(Model).modes.sideBySide)
		})
	}
}

func TestModel_SideBySideFullContextFileRendersUnified(t *testing.T) {
	m := sideBySideModel(t)
	m.file.lines = []diff.DiffLine{
		{OldNum: 1, NewNum: 1, Content: "# document", ChangeType: diff.ChangeContext},
		{OldNum: 2, NewNum: 2, Content: "prose line", ChangeType: diff.ChangeContext},
	}
	m.file.highlighted = nil
	m.rebuildSideBySideRows()
	m.invalidateRenderCaches()

	out := ansi.Strip(m.renderDiff())
	assert.NotContains(t, out, "│", "a context-only file must not render as two halves")
	assert.Equal(t, 1, strings.Count(out, "prose line"), "each line paints once, full width")
}

func TestModel_SideBySideAnnotationInputVisibleBelowLeftBlock(t *testing.T) {
	// the input for a right-half line renders below the left half's annotation
	// block, so the keep-visible scroll must count that block's rows — computing
	// the input row as cursorY + own height left it hidden past the viewport edge
	m := sideBySideModel(t)
	m.store.Add(annotation.Annotation{
		File: "a.go", Line: 14, Type: string(diff.ChangeRemove),
		Comment: "first line\nsecond line\nthird line",
	})
	m.nav.diffCursor = 4 // the add sharing the annotated row
	m.layout.viewport.Height = 3
	m.layout.viewport.SetContent(m.renderDiff())
	m.annot.annotating = true

	annotationSet := m.buildAnnotationSet()
	leftRows := m.lineAnnotationRows(2, annotationSet)
	require.Greater(t, leftRows, 1, "fixture must put a multi-row block above the input")

	m.ensureLineAnnotationInputVisible()

	inputY := m.cursorViewportYUsing(nil, annotationSet) + 1 + leftRows
	bottom := m.layout.viewport.YOffset + m.layout.viewport.Height - 1
	assert.GreaterOrEqual(t, bottom, inputY, "the input row must end up inside the viewport")
}

func TestModel_SideBySideSearchTraversesMatchesInRowOrder(t *testing.T) {
	// matches live in diff-line order, where a change run is all removes then all
	// adds; traversing that with n scrolled the viewport back up to the top of the
	// block on reaching the first add. In the split layout n/N follow rows instead.
	m := sideBySideModel(t)
	m.layout.focus = paneDiff
	m.nav.diffCursor = 0
	m.search.input.SetValue("return")
	m.submitSearch()

	// "return" matches the remove at idx 2 (row 2), the add at idx 4 (row 2) and
	// the trailing context at idx 6 (row 4)
	require.Equal(t, []int{2, 4, 6}, m.search.matches, "row order: left half before right half within a row")

	visited := make([]int, 0, 3)
	for range 3 {
		m.nextSearchMatch()
		visited = append(visited, m.nav.diffCursor)
	}
	assert.Equal(t, []int{4, 6, 2}, visited, "n walks rows forward and wraps")

	rowOf := m.sideBySideRowOf
	assert.LessOrEqual(t, rowOf(2), rowOf(4), "guard: the pair shares a row")

	t.Run("toggling the layout re-sorts and keeps the selection", func(t *testing.T) {
		m.toggleSideBySide() // off → index order
		assert.Equal(t, []int{2, 4, 6}, m.search.matches)
		assert.Equal(t, 2, m.search.matches[m.search.cursor], "selected match survives the flip")
	})
}

func TestModel_SideBySideSearchOrderReordersAcrossTheRunSplit(t *testing.T) {
	// the fixture where index order and row order genuinely disagree: the run is
	// stored as del,del,add,add, so the second remove (row 2) has a SMALLER index
	// than the first add (row 1). Index-order traversal visits row 2 before row 1.
	m := sideBySideModel(t)
	m.file.lines = []diff.DiffLine{
		{OldNum: 1, NewNum: 1, Content: "ctx", ChangeType: diff.ChangeContext},
		{OldNum: 2, Content: "plain old a", ChangeType: diff.ChangeRemove},
		{OldNum: 3, Content: "HIT old b", ChangeType: diff.ChangeRemove},
		{NewNum: 2, Content: "HIT new a", ChangeType: diff.ChangeAdd},
		{NewNum: 3, Content: "plain new b", ChangeType: diff.ChangeAdd},
	}
	m.file.highlighted = nil
	m.rebuildSideBySideRows()
	m.invalidateRenderCaches()
	m.layout.focus = paneDiff
	m.nav.diffCursor = 0
	m.search.input.SetValue("hit")
	m.submitSearch()

	// rows: 1={old a, HIT new a}, 2={HIT old b, plain new b}. The add at index 3
	// sits a row ABOVE the remove at index 2.
	assert.Equal(t, []int{3, 2}, m.search.matches,
		"matches are sorted by row, not by diff-line index")

	m.nav.diffCursor = 0
	m.search.cursor = len(m.search.matches) - 1 // so the first n wraps to the top
	m.nextSearchMatch()
	first := m.nav.diffCursor
	m.nextSearchMatch()
	second := m.nav.diffCursor
	assert.Less(t, m.sideBySideRowOf(first), m.sideBySideRowOf(second),
		"n moves down the rows even though the indices run the other way")
}

func TestModel_AnnotWrapWidth(t *testing.T) {
	m := sideBySideModel(t)
	leftW, rightW := m.sideBySideHalfWidths()
	full := m.diffContentWidth() - 1

	assert.Equal(t, leftW, m.annotWrapWidth(2), "removed line wraps in the left half")
	assert.Equal(t, rightW, m.annotWrapWidth(4), "added line wraps in the right half")
	assert.Equal(t, full, m.annotWrapWidth(0), "context line is both halves, so its block spans the pane")
	assert.Equal(t, full, m.annotWrapWidth(-1), "file-level annotation spans the pane")

	m.modes.sideBySide = false
	assert.Equal(t, full, m.annotWrapWidth(4), "unified layout has no halves to confine to")
}

func TestModel_SideBySideAnnotationStaysInItsHalf(t *testing.T) {
	// diff line indexes in sideBySideModel: 0 context, 2 removed and 4 added share a row.
	const (
		contextIdx = 0
		removeIdx  = 2
		addIdx     = 4
	)

	tests := []struct {
		name      string
		idx       int
		line      int
		changeTyp diff.ChangeType
		wantHalf  sideBySideHalf
		wantSplit bool
	}{
		{"left half keeps its block", removeIdx, 14, diff.ChangeRemove, sideBySideOld, true},
		{"right half keeps its block", addIdx, 14, diff.ChangeAdd, sideBySideNew, true},
		{"context line spans the pane", contextIdx, 12, diff.ChangeContext, sideBySideOld, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := sideBySideModel(t)
			m.store.Add(annotation.Annotation{
				File: "a.go", Line: tt.line, Type: string(tt.changeTyp), Comment: "note body",
			})
			m.invalidateRenderCaches()

			rows := strings.Split(strings.TrimRight(ansi.Strip(m.renderDiff()), "\n"), "\n")
			row := rowContaining(t, rows, "note body")
			if !tt.wantSplit {
				assert.NotContains(t, row, "│", "a pane-wide block has no separator to keep")
				return
			}
			assertHalfConfined(t, row, "note body", tt.wantHalf)
			assert.Equal(t, separatorColumn(t, rows[0]), separatorColumn(t, row),
				"the block must not move the separator")
		})
	}

	t.Run("input follows the cursor's half", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.nav.diffCursor = addIdx
		m.startAnnotation()
		m.annot.input.SetValue("typed text")

		rows := strings.Split(strings.TrimRight(ansi.Strip(m.renderDiff()), "\n"), "\n")
		assertHalfConfined(t, rowContaining(t, rows, "typed text"), "typed text", sideBySideNew)
		_, rightW := m.sideBySideHalfWidths()
		assert.LessOrEqual(t, m.annot.input.Width, rightW, "input must fit its half")
	})
}

// rowContaining returns the single rendered row carrying body.
func rowContaining(t *testing.T, rows []string, body string) string {
	t.Helper()
	for _, row := range rows {
		if strings.Contains(row, body) {
			return row
		}
	}
	t.Fatalf("no rendered row carries %q", body)
	return ""
}

// assertHalfConfined checks body sits on the requested side of the separator and
// the other half carries nothing but pane background.
func assertHalfConfined(t *testing.T, row, body string, side sideBySideHalf) {
	t.Helper()
	sep := strings.Index(row, "│")
	require.GreaterOrEqual(t, sep, 0, "row has no separator: %q", row)
	at := strings.Index(row, body)
	if side == sideBySideOld {
		assert.Less(t, at, sep, "body must sit left of the separator")
		assert.Empty(t, strings.TrimSpace(strings.TrimPrefix(row[sep:], "│")), "right half must stay empty")
		return
	}
	assert.Greater(t, at, sep, "body must sit right of the separator")
	assert.Empty(t, strings.TrimSpace(row[:sep]), "left half must stay empty")
}
