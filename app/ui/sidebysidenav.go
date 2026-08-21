package ui

import "github.com/umputun/revdiff/app/diff"

// cursor movement for the side-by-side layout: j/k walk visual rows, h/l pick
// the half within a row. Rows rather than diff lines because a change run is
// stored as all removes then all adds — index order would walk the left column
// and then jump the viewport back to the top of the block, and the page-motion
// walks in diffnav.go measure progress as a visual-row delta, so a backwards
// step would read as no progress. The cursor stays an index into m.file.lines;
// only the order of the steps changes.

// moveSideBySideCursorDown advances the cursor one visual row, or onto the next
// annotation row. Same obligation as moveDiffCursorDownWithHunks:
// cursorOnAnnotation may only be cleared together with an advancing diffCursor,
// or the page-motion walk reads the flip as progress forever and wedges the
// event loop.
func (m *Model) moveSideBySideCursorDown() {
	if m.annot.cursorOnAnnotation {
		// the right half's annotation block renders directly below the left half's
		if next, ok := m.sideBySideAnnotationBelow(m.nav.diffCursor); ok {
			m.nav.diffCursor = next
			return
		}
		if idx, ok := m.sideBySideStepRow(m.nav.diffCursor, 1); ok {
			m.annot.cursorOnAnnotation = false
			m.nav.diffCursor = idx
		}
		return
	}

	// annotation blocks hang below the ROW, so the walk visits them whichever
	// half the cursor stands on — skipping the other half's block would make
	// down and up stop being inverses
	if first, ok := m.sideBySideFirstAnnotationInRow(m.nav.diffCursor); ok {
		m.annot.cursorOnAnnotation = true
		m.nav.diffCursor = first
		return
	}
	if idx, ok := m.sideBySideStepRow(m.nav.diffCursor, 1); ok {
		m.nav.diffCursor = idx
	}
}

// moveSideBySideCursorUp moves the cursor one visual row up, or onto the
// annotation row above. Unlike the downward walk, clearing cursorOnAnnotation
// without moving diffCursor IS the upward step: the annotation renders below
// its diff line.
func (m *Model) moveSideBySideCursorUp() {
	if m.annot.cursorOnAnnotation {
		if prev, ok := m.sideBySideAnnotationAbove(m.nav.diffCursor); ok {
			m.nav.diffCursor = prev
			return
		}
		// land on the sticky half rather than the block owner's, so the side
		// preference survives a detour through the other half's annotation
		m.annot.cursorOnAnnotation = false
		if idx := m.sideBySideLineOnSide(m.sideBySideRowOf(m.nav.diffCursor), m.sideBySide.stickySide); idx >= 0 {
			m.nav.diffCursor = idx
		}
		return
	}

	idx, ok := m.sideBySideStepRow(m.nav.diffCursor, -1)
	if !ok {
		// at the top: fall through to the file-level annotation line when there is one
		if m.nav.diffCursor >= 0 && m.hasFileAnnotation() {
			m.nav.diffCursor = -1
		}
		return
	}
	m.nav.diffCursor = idx
	// land on the arrived-at row's bottom-most annotation row
	if last, ok := m.sideBySideLastAnnotationInRow(idx); ok {
		m.nav.diffCursor = last
		m.annot.cursorOnAnnotation = true
	}
}

// sideBySideStepRow returns the diff line one row away in the given direction,
// on the preferred half, skipping dividers and rows that resolve to nothing.
func (m Model) sideBySideStepRow(idx, dir int) (int, bool) {
	start := m.sideBySideRowOf(idx)
	if idx < 0 {
		// on the file annotation line, the first row is the next step down
		start = -1
		if dir < 0 {
			return 0, false
		}
	}
	for r := start + dir; r >= 0 && r < len(m.sideBySide.rows); r += dir {
		cand := m.sideBySideLineOnSide(r, m.sideBySide.stickySide)
		if cand < 0 || cand >= len(m.file.lines) {
			continue
		}
		if m.file.lines[cand].ChangeType == diff.ChangeDivider {
			continue // dividers mark skipped regions and host no cursor actions
		}
		return cand, true
	}
	return 0, false
}

// sideBySideAnnotationBelow returns the line whose annotation block renders
// directly below the one at idx, within the same row. Only the left half has a
// block under it, since renderSideBySideAnnotations paints left first. The two
// directions are separate helpers on purpose: inferring direction from
// oldIdx < newIdx holds only while a run emits all removes before its adds.
func (m Model) sideBySideAnnotationBelow(idx int) (int, bool) {
	row, ok := m.sideBySideRowFor(idx)
	if !ok || row.oldIdx != idx || row.newIdx == sideBySideFiller || row.newIdx == idx {
		return 0, false
	}
	if !m.lineHasAnnotation(row.newIdx) {
		return 0, false
	}
	return row.newIdx, true
}

// sideBySideAnnotationAbove is the mirror of sideBySideAnnotationBelow: only the
// right half has another half's block above its own.
func (m Model) sideBySideAnnotationAbove(idx int) (int, bool) {
	row, ok := m.sideBySideRowFor(idx)
	if !ok || row.newIdx != idx || row.oldIdx == sideBySideFiller || row.oldIdx == idx {
		return 0, false
	}
	if !m.lineHasAnnotation(row.oldIdx) {
		return 0, false
	}
	return row.oldIdx, true
}

// sideBySideRowFor returns the row holding the diff line at idx.
func (m Model) sideBySideRowFor(idx int) (sideBySideRow, bool) {
	r := m.sideBySideRowOf(idx)
	if r < 0 || r >= len(m.sideBySide.rows) {
		return sideBySideRow{}, false
	}
	return m.sideBySide.rows[r], true
}

// sideBySideFirstAnnotationInRow returns the line owning the top-most annotation
// block under idx's row. Which half the cursor is on does not enter into it:
// blocks belong to the row.
func (m Model) sideBySideFirstAnnotationInRow(idx int) (int, bool) {
	row, ok := m.sideBySideRowFor(idx)
	if !ok {
		return 0, false
	}
	if row.oldIdx != sideBySideFiller && m.lineHasAnnotation(row.oldIdx) {
		return row.oldIdx, true
	}
	if row.newIdx != sideBySideFiller && row.newIdx != row.oldIdx && m.lineHasAnnotation(row.newIdx) {
		return row.newIdx, true
	}
	return 0, false
}

// sideBySideLastAnnotationInRow returns the line owning the bottom-most
// annotation block under idx's row.
func (m Model) sideBySideLastAnnotationInRow(idx int) (int, bool) {
	row, ok := m.sideBySideRowFor(idx)
	if !ok {
		return 0, false
	}
	if row.newIdx != sideBySideFiller && m.lineHasAnnotation(row.newIdx) {
		return row.newIdx, true
	}
	if row.oldIdx != sideBySideFiller && m.lineHasAnnotation(row.oldIdx) {
		return row.oldIdx, true
	}
	return 0, false
}

// lineHasAnnotation reports whether the diff line at idx carries an inline
// annotation. Dividers never do.
func (m Model) lineHasAnnotation(idx int) bool {
	if idx < 0 || idx >= len(m.file.lines) {
		return false
	}
	dl := m.file.lines[idx]
	if dl.ChangeType == diff.ChangeDivider {
		return false
	}
	return m.store.Has(m.file.name, m.diffLineNum(dl), string(dl.ChangeType))
}

// switchSideBySideSide moves the cursor to the requested half of its current row
// and records the preference for later row steps. It reports whether the key was
// consumed: h on a cursor already at the left half is not, falling through to
// its usual meaning of focusing the tree pane; l at the right half is consumed.
func (m *Model) switchSideBySideSide(side sideBySideHalf) bool {
	if !m.sideBySideActive() || m.layout.focus != paneDiff {
		return false
	}
	if side == sideBySideOld && m.sideBySide.stickySide == sideBySideOld {
		return false
	}
	m.sideBySide.stickySide = side
	m.annot.cursorOnAnnotation = false
	if idx := m.sideBySideLineOnSide(m.sideBySideRowOf(m.nav.diffCursor), side); idx >= 0 {
		m.nav.diffCursor = idx
	}
	m.syncViewportToCursor()
	return true
}

// sideBySideHalfAtColumn maps a terminal column to the half it falls in;
// anything at or past the separator column belongs to the new half.
func (m Model) sideBySideHalfAtColumn(x int) sideBySideHalf {
	leftW, _ := m.sideBySideHalfWidths()
	// pane border (1) + the left half's own cursor cell (1), plus the tree pane and
	// its borders when it is showing
	contentStart := 2
	if !m.treePaneHidden() {
		contentStart += m.layout.treeWidth + 2
	}
	if x < contentStart+leftW {
		return sideBySideOld
	}
	return sideBySideNew
}
