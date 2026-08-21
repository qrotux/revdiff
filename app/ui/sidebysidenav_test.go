package ui

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/revdiff/app/annotation"
	"github.com/umputun/revdiff/app/diff"
)

// walkCursor presses the given motion n times and records the cursor position
// after each press, as (diffCursor, cursorOnAnnotation) pairs.
type cursorStop struct {
	idx     int
	onAnnot bool
}

func walkCursor(m *Model, steps int, down bool) []cursorStop {
	stops := make([]cursorStop, 0, steps)
	for range steps {
		if down {
			m.moveDiffCursorDown()
		} else {
			m.moveDiffCursorUp()
		}
		stops = append(stops, cursorStop{m.nav.diffCursor, m.annot.cursorOnAnnotation})
	}
	return stops
}

func TestModel_SideBySideCursorWalksRowsNotLines(t *testing.T) {
	m := sideBySideModel(t)
	m.layout.focus = paneDiff
	m.nav.diffCursor = 0

	// rows are: 0 {ctx}, 1 {del 1 / add 3}, 2 {del 2 / add 4}, 3 {filler / add 5}, 4 {ctx}
	got := walkCursor(&m, 5, true)
	assert.Equal(t, []cursorStop{{1, false}, {2, false}, {5, false}, {6, false}, {6, false}}, got,
		"down walks one row per press, staying on the left half until it is filler")

	assert.Equal(t, []int{0, 1, 2, 3, 4},
		rowsOfStops(m, []cursorStop{{0, false}, {1, false}, {2, false}, {5, false}, {6, false}}),
		"every stop is a distinct row, in order")
}

// rowsOfStops maps recorded cursor stops to their row indices.
func rowsOfStops(m Model, stops []cursorStop) []int {
	rows := make([]int, len(stops))
	for i, s := range stops {
		rows[i] = m.sideBySideRowOf(s.idx)
	}
	return rows
}

func TestModel_SideBySideCursorRowStartNeverGoesBackwards(t *testing.T) {
	// the defect this guards: walking m.file.lines directly would send the cursor
	// down the left column and then back up to the top of the change block on the
	// first add, scrolling the viewport backwards mid-keypress
	m := sideBySideModel(t)
	m.layout.focus = paneDiff
	m.nav.diffCursor = 0
	annotationSet := m.buildAnnotationSet()

	prev := m.lineRowStart(m.nav.diffCursor, nil, annotationSet)
	for range 10 {
		before := m.nav.diffCursor
		m.moveDiffCursorDown()
		if m.nav.diffCursor == before {
			break
		}
		row := m.lineRowStart(m.nav.diffCursor, nil, annotationSet)
		assert.GreaterOrEqual(t, row, prev, "row start went backwards at line %d", m.nav.diffCursor)
		prev = row
	}
}

func TestModel_SideBySideCursorUpIsTheInverseOfDown(t *testing.T) {
	m := sideBySideModel(t)
	m.layout.focus = paneDiff
	m.nav.diffCursor = 0

	down := walkCursor(&m, 4, true)
	require.Equal(t, cursorStop{6, false}, down[len(down)-1])

	up := walkCursor(&m, 4, false)
	assert.Equal(t, []cursorStop{{5, false}, {2, false}, {1, false}, {0, false}}, up,
		"up retraces the same rows in reverse")
}

func TestModel_SideBySideCursorStepsThroughBothAnnotationBlocks(t *testing.T) {
	m := sideBySideModel(t)
	m.layout.focus = paneDiff
	m.store.Add(annotation.Annotation{
		File: "a.go", Line: 14, Type: string(diff.ChangeRemove), Comment: "old side",
	})
	m.store.Add(annotation.Annotation{
		File: "a.go", Line: 14, Type: string(diff.ChangeAdd), Comment: "new side",
	})
	m.nav.diffCursor = 1

	got := walkCursor(&m, 4, true)
	assert.Equal(t, []cursorStop{{2, false}, {2, true}, {4, true}, {5, false}}, got,
		"the shared row, then the left half's block, then the right half's, then the next row")

	up := walkCursor(&m, 4, false)
	assert.Equal(t, []cursorStop{{4, true}, {2, true}, {2, false}, {1, false}}, up,
		"upward retraces both blocks in reverse")
}

func TestModel_SideBySideSwitchSide(t *testing.T) {
	t.Run("l moves to the right half and is consumed", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.nav.diffCursor = 1 // the remove of a paired row

		assert.True(t, m.switchSideBySideSide(sideBySideNew))
		assert.Equal(t, 3, m.nav.diffCursor, "cursor lands on the add sharing the row")
		assert.Equal(t, sideBySideNew, m.sideBySide.stickySide)
	})

	t.Run("l at the right half is consumed but does not move", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.sideBySide.stickySide = sideBySideNew
		m.nav.diffCursor = 3

		assert.True(t, m.switchSideBySideSide(sideBySideNew))
		assert.Equal(t, 3, m.nav.diffCursor)
	})

	t.Run("h from the right half moves left and is consumed", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.sideBySide.stickySide = sideBySideNew
		m.nav.diffCursor = 3

		assert.True(t, m.switchSideBySideSide(sideBySideOld))
		assert.Equal(t, 1, m.nav.diffCursor)
		assert.Equal(t, sideBySideOld, m.sideBySide.stickySide)
	})

	t.Run("h at the left half falls through to the pane switch", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.nav.diffCursor = 1

		assert.False(t, m.switchSideBySideSide(sideBySideOld),
			"not consumed, so the key keeps its usual meaning of leaving the pane")
	})

	t.Run("inactive layout never consumes the key", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.modes.sideBySide = false

		assert.False(t, m.switchSideBySideSide(sideBySideNew))
	})

	t.Run("side preference survives a filler half", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.nav.diffCursor = 3
		m.sideBySide.stickySide = sideBySideNew

		got := walkCursor(&m, 3, true)
		assert.Equal(t, []cursorStop{{4, false}, {5, false}, {6, false}}, got,
			"the right half is followed through the row whose left half is filler")
	})
}

func TestModel_SideBySideSideAtColumn(t *testing.T) {
	m := sideBySideModel(t)
	m.layout.treeHidden = true
	leftW, _ := m.sideBySideHalfWidths()

	tests := []struct {
		name string
		x    int
		want sideBySideHalf
	}{
		{"pane border", 0, sideBySideOld},
		{"left half content", 10, sideBySideOld},
		{"last left column", leftW + 1, sideBySideOld},
		{"separator column", leftW + 2, sideBySideNew},
		{"right half content", leftW + 20, sideBySideNew},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, m.sideBySideHalfAtColumn(tt.x))
		})
	}
}

func TestModel_SideBySideClickPicksHalfByColumn(t *testing.T) {
	m := sideBySideModel(t)
	m.layout.treeHidden = true
	m.layout.focus = paneTree
	leftW, _ := m.sideBySideHalfWidths()
	row := m.diffTopRow() + 1 // the first paired row

	res, _ := m.clickDiff(leftW+20, row)
	right := res.(Model)
	assert.Equal(t, 3, right.nav.diffCursor, "a click right of the separator selects the add")
	assert.Equal(t, sideBySideNew, right.sideBySide.stickySide, "and the click sets the preference for later steps")

	res, _ = m.clickDiff(5, row)
	left := res.(Model)
	assert.Equal(t, 1, left.nav.diffCursor, "a click left of the separator selects the remove")
	assert.Equal(t, sideBySideOld, left.sideBySide.stickySide)
}

func TestModel_SideBySideCursorVisitsOppositeHalfAnnotation(t *testing.T) {
	// the annotation blocks hang below the row, not below one half: standing on
	// the left line, j must still visit the right half's block before the next
	// row, or j and k stop being inverses (k arrives at that block from below)
	t.Run("annotation on the right, cursor walks the left", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.store.Add(annotation.Annotation{
			File: "a.go", Line: 14, Type: string(diff.ChangeAdd), Comment: "right only",
		})
		m.nav.diffCursor = 2 // the remove sharing the annotated row, no annotation of its own

		down := walkCursor(&m, 2, true)
		assert.Equal(t, []cursorStop{{4, true}, {5, false}}, down,
			"j visits the right half's block before leaving the row")

		up := walkCursor(&m, 2, false)
		assert.Equal(t, []cursorStop{{4, true}, {2, false}}, up,
			"k retraces the block and lands back on the sticky (left) half")
	})

	t.Run("annotation on the left, cursor walks the right", func(t *testing.T) {
		m := sideBySideModel(t)
		m.layout.focus = paneDiff
		m.store.Add(annotation.Annotation{
			File: "a.go", Line: 14, Type: string(diff.ChangeRemove), Comment: "left only",
		})
		m.sideBySide.stickySide = sideBySideNew
		m.nav.diffCursor = 4 // the add sharing the annotated row

		down := walkCursor(&m, 2, true)
		assert.Equal(t, []cursorStop{{2, true}, {5, false}}, down,
			"j visits the left half's block even from the right line")

		up := walkCursor(&m, 2, false)
		assert.Equal(t, []cursorStop{{2, true}, {4, false}}, up,
			"k retraces the block and lands back on the sticky (right) half")
	})
}

func TestModel_SideBySideDownThenUpReturnsToTheSameRow(t *testing.T) {
	// inverse property over every start position and every annotation placement:
	// one j then one k must come back to the same visual row and block state
	placements := map[string][]annotation.Annotation{
		"no annotations": {},
		"left only":      {{File: "a.go", Line: 14, Type: string(diff.ChangeRemove), Comment: "l"}},
		"right only":     {{File: "a.go", Line: 14, Type: string(diff.ChangeAdd), Comment: "r"}},
		"both": {
			{File: "a.go", Line: 14, Type: string(diff.ChangeRemove), Comment: "l"},
			{File: "a.go", Line: 14, Type: string(diff.ChangeAdd), Comment: "r"},
		},
	}
	for name, anns := range placements {
		t.Run(name, func(t *testing.T) {
			m := sideBySideModel(t)
			m.layout.focus = paneDiff
			for _, a := range anns {
				m.store.Add(a)
			}
			for start := range len(m.file.lines) - 1 {
				m.nav.diffCursor = start
				m.annot.cursorOnAnnotation = false
				m.moveDiffCursorDown()
				downRow := m.sideBySideRowOf(m.nav.diffCursor)
				downAnnot := m.annot.cursorOnAnnotation
				m.moveDiffCursorUp()
				assert.Equal(t, m.sideBySideRowOf(start), m.sideBySideRowOf(m.nav.diffCursor),
					"start=%d: k after j must return to the starting row (went via row %d annot=%v)",
					start, downRow, downAnnot)
				assert.False(t, m.annot.cursorOnAnnotation,
					"start=%d: back on the diff row, not a block", start)
			}
		})
	}
}
