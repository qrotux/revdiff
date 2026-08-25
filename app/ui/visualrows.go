package ui

import (
	"slices"

	"github.com/umputun/revdiff/app/diff"
)

// visual-row primitives: the single source of truth for where a diff line
// starts on screen and how many rows it occupies. Everything that maps between
// diff-line indices and viewport rows takes its numbers from here.
//
// The rule these primitives enforce: a start row is never derived by summing
// per-line heights outside this file. In side-by-side mode a paired remove/add
// row is one visual row shared by two diff lines, so a local sum counts the
// shared row and its annotation block twice.

// rowSpan returns the number of visual rows the diff lines in [from, to) occupy.
// bounds clamp to the current file; an empty or inverted range returns 0.
// use this for the height of a stretch of lines — never a hand-rolled loop over
// hunkLineHeight, which double-counts once two diff lines can share one row.
func (m Model) rowSpan(from, to int, hunks []int, annotationSet map[string]bool) int {
	from = max(from, 0)
	to = min(to, len(m.file.lines))
	if from >= to {
		return 0
	}
	if m.sideBySideActive() {
		// the span is the distance between row tops, never a sum of line heights
		return m.sideBySideRowTop(m.sideBySideRowOf(to), annotationSet) - m.sideBySideRowTop(m.sideBySideRowOf(from), annotationSet)
	}
	rows := 0
	for i := from; i < to; i++ {
		rows += m.hunkLineHeight(i, hunks, annotationSet)
	}
	return rows
}

// lineRowStart returns the first visual row occupied by the diff line at idx,
// counted from the top of the rendered diff content — so the file-level
// annotation header, which renders above every diff line, is included.
// idx == len(m.file.lines) returns the total content row count, which lets a
// caller express the span of a trailing stretch as a difference of two starts.
func (m Model) lineRowStart(idx int, hunks []int, annotationSet map[string]bool) int {
	if m.sideBySideActive() {
		return m.fileAnnotationRows() + m.sideBySideRowTop(m.sideBySideRowOf(idx), annotationSet)
	}
	return m.fileAnnotationRows() + m.rowSpan(0, idx, hunks, annotationSet)
}

// fileAnnotationRows returns the row count of the file-level annotation header,
// or 0 when the file has none. every row start is offset by it.
func (m Model) fileAnnotationRows() int {
	if !m.hasFileAnnotation() {
		return 0
	}
	return m.wrappedAnnotationLineCount(annotKeyFile, -1)
}

// hunkLineHeight returns the visual row count for a single diff line,
// including collapsed visibility, wrap, and inline annotation.
// this is the height primitive: the only place that decides how tall one diff
// line renders, and rowSpan is the only place allowed to add heights up.
func (m Model) hunkLineHeight(idx int, hunks []int, annotationSet map[string]bool) int {
	if m.sideBySideActive() {
		// the row plus every annotation block below it, including the other half's:
		// the cursor's visible extent is the whole row, so a caller keeping it on
		// screen must not clip the neighbour's annotation
		return 1 + m.sideBySideRowAnnotationRows(m.sideBySideRowOf(idx), annotationSet)
	}
	if m.isCollapsedHidden(idx, hunks) {
		return 0
	}
	if m.isDeleteOnlyPlaceholder(idx, hunks) {
		return m.deletePlaceholderVisualHeight(idx)
	}
	return m.wrappedLineCount(idx) + m.lineAnnotationRows(idx, annotationSet)
}

// lineAnnotationRows returns the injected annotation row count for the diff line
// at idx, or 0 when it carries no annotation. dividers never host one.
func (m Model) lineAnnotationRows(idx int, annotationSet map[string]bool) int {
	if idx < 0 || idx >= len(m.file.lines) {
		return 0
	}
	dl := m.file.lines[idx]
	if dl.ChangeType == diff.ChangeDivider {
		return 0
	}
	key := m.annotationKey(m.diffLineNum(dl), string(dl.ChangeType))
	if !annotationSet[key] {
		return 0
	}
	return m.wrappedAnnotationLineCount(key, idx)
}

// cursorViewportY computes the actual viewport Y position of the cursor,
// accounting for injected annotation lines and the file-level annotation line.
// in collapsed mode, hidden removed lines (those in non-expanded hunks) are not counted.
func (m Model) cursorViewportY() int {
	var hunks []int
	if m.modes.collapsed.enabled {
		hunks = m.findHunks()
	}
	return m.cursorViewportYUsing(hunks, m.buildAnnotationSet())
}

// cursorViewportYUsing is the same as cursorViewportY but accepts pre-built
// hunks and annotationSet to avoid redundant computation when the caller
// already has them (e.g. centerHunkInViewport).
func (m Model) cursorViewportYUsing(hunks []int, annotationSet map[string]bool) int {
	if m.file.name == "" || len(m.file.lines) == 0 {
		return max(0, m.nav.diffCursor)
	}
	if m.nav.diffCursor == -1 {
		return 0
	}

	y := m.lineRowStart(m.nav.diffCursor, hunks, annotationSet)
	if m.annot.cursorOnAnnotation {
		y += m.cursorAnnotationRowOffset(m.nav.diffCursor, annotationSet)
	}
	return y
}

// cursorAnnotationRowOffset returns how many rows separate the top of a diff
// line's own first row from the first row of its annotation block. Unified: the
// line's wrap-continuation rows. Side-by-side: the shared row, plus the left
// half's annotation block when this line sits on the right half.
func (m Model) cursorAnnotationRowOffset(idx int, annotationSet map[string]bool) int {
	if m.sideBySideActive() {
		return m.sideBySideAnnotationRowOffset(idx, annotationSet)
	}
	return m.wrappedLineCount(idx)
}

// cursorVisualOffsets returns the top visual row for every diff line. Page
// motions build this index once so each cursor step can read its visual
// position in O(1) instead of rescanning all preceding lines. the values are
// lineRowStart for every index, produced in a single pass.
func (m Model) cursorVisualOffsets(hunks []int, annotationSet map[string]bool) []int {
	offsets := make([]int, len(m.file.lines))
	y := m.fileAnnotationRows()
	if m.sideBySideActive() {
		// walk rows, not lines: both halves of a paired row share its start
		rowTops := make([]int, len(m.sideBySide.rows))
		for r := range m.sideBySide.rows {
			rowTops[r] = y
			y += 1 + m.sideBySideRowAnnotationRows(r, annotationSet)
		}
		for i := range m.file.lines {
			offsets[i] = rowTops[m.sideBySide.rowOfLine[i]]
		}
		return offsets
	}
	for i := range m.file.lines {
		offsets[i] = y
		y += m.hunkLineHeight(i, hunks, annotationSet)
	}
	return offsets
}

// cursorViewportYFromOffsets returns the current cursor's visual row from a
// pre-built line-offset index. offsets must come from cursorVisualOffsets for
// the current m.file.lines, annotationSet must be the set those offsets were
// built with, and m.nav.diffCursor must be in [-1, len(offsets)).
func (m Model) cursorViewportYFromOffsets(offsets []int, annotationSet map[string]bool) int {
	if m.file.name == "" || len(offsets) == 0 {
		return max(0, m.nav.diffCursor)
	}
	if m.nav.diffCursor == -1 {
		return 0
	}
	y := offsets[m.nav.diffCursor]
	if m.annot.cursorOnAnnotation {
		y += m.cursorAnnotationRowOffset(m.nav.diffCursor, annotationSet)
	}
	return y
}

// cursorVisualRange returns the top and bottom viewport Y coordinates the
// cursor currently occupies. when the cursor is on a diff row, bottom spans
// any wrap-continuation rows plus any injected annotation rows below it;
// when the cursor is on an annotation sub-line, bottom spans only the
// annotation rows (the diff row sits above top). callers keeping the cursor
// "visible" use this range to preserve the full logical extent, not just the
// top row.
func (m Model) cursorVisualRange() (top, bottom int) {
	var hunks []int
	if m.modes.collapsed.enabled {
		hunks = m.findHunks()
	}
	annotationSet := m.buildAnnotationSet()
	top = m.cursorViewportYUsing(hunks, annotationSet)
	h := max(m.cursorVisualHeight(hunks, annotationSet), 1)
	return top, top + h - 1
}

// rowOnAnnotationSubLine reports whether relRow (0-based, relative to the first
// visual row of the diff line at idx) targets the injected annotation sub-line
// below that diff line. h is the total visual height of the diff line (wrap rows
// plus any injected annotation rows). delete-only placeholders always return
// false because renderCollapsedDiff skips annotation rendering for them, even
// when the underlying removed line has an annotation.
func (m Model) rowOnAnnotationSubLine(idx, relRow, h int, hunks []int, annSet map[string]bool) bool {
	if m.isDeleteOnlyPlaceholder(idx, hunks) {
		return false
	}
	dl := m.file.lines[idx]
	if dl.ChangeType == diff.ChangeDivider {
		return false
	}
	key := m.annotationKey(m.diffLineNum(dl), string(dl.ChangeType))
	if !annSet[key] {
		return false
	}
	annRows := m.wrappedAnnotationLineCount(key, idx)
	return annRows > 0 && relRow >= h-annRows
}

// visualRowToDiffLine maps a visual row within the diff viewport content back
// to a diff-line index. row is 0-based relative to the first visible content
// row of the viewport (caller must add YOffset and subtract any header rows).
// when the file has a file-level annotation, rows covered by that annotation
// map to idx=-1. the onAnnotation return value mirrors the semantics of
// m.annot.cursorOnAnnotation: true when the row falls on an injected
// annotation sub-line rather than the diff line (or its wrap-continuation)
// itself. this is the inverse of cursorVisualRange + cursorViewportYUsing.
//
// the running total here deliberately accumulates outside rowSpan: this is a
// linear scan for the line that contains a row, not a start lookup. side-by-side
// answers the question by table lookup and takes its own branch.
//
// edge cases: empty m.file.lines returns (m.nav.diffCursor, false); row < 0
// returns (-1, false) when a file-level annotation is present, else
// (firstVisibleIdx, false); rows past the last line return the last valid
// index.
func (m Model) visualRowToDiffLine(row int) (idx int, onAnnotation bool) {
	if len(m.file.lines) == 0 {
		if m.hasFileAnnotation() && row >= 0 && row < m.wrappedAnnotationLineCount(annotKeyFile, -1) {
			return -1, false
		}
		return m.nav.diffCursor, false
	}

	var hunks []int
	if m.modes.collapsed.enabled {
		hunks = m.findHunks()
	}
	annSet := m.buildAnnotationSet()

	if m.sideBySideActive() {
		return m.sideBySideLineAtRow(row, m.sideBySide.stickySide, annSet)
	}

	running := 0
	if m.hasFileAnnotation() {
		fileRows := m.wrappedAnnotationLineCount(annotKeyFile, -1)
		if row < fileRows {
			return -1, false
		}
		running = fileRows
	} else if row < 0 {
		// no file annotation, row above the top: pick the first visible line
		for i := range m.file.lines {
			if m.hunkLineHeight(i, hunks, annSet) > 0 {
				return i, false
			}
		}
		return 0, false
	}

	for i := range m.file.lines {
		h := m.hunkLineHeight(i, hunks, annSet)
		if h == 0 {
			continue
		}
		if row < running+h {
			return i, m.rowOnAnnotationSubLine(i, row-running, h, hunks, annSet)
		}
		running += h
	}
	// row past the last visible line: return the last visible line index
	for i := range slices.Backward(m.file.lines) {
		if m.hunkLineHeight(i, hunks, annSet) > 0 {
			return i, false
		}
	}
	return len(m.file.lines) - 1, false
}

// cursorVisualHeight returns the number of visual rows occupied by the cursor.
// branches, in order of evaluation:
//   - cursor on the file-level annotation line → file annotation's wrapped row count
//   - diffCursor out of range (empty or not loaded) → 1
//   - cursor on annotation sub-line of a divider (defensive; unreachable today) → 1
//   - cursor on annotation sub-line of a regular line → annotation's own wrapped row count
//   - cursor on the diff row → hunkLineHeight (wrap + injected annotation rows)
//
// hunks and annotationSet are supplied by the caller to avoid redundant
// computation when they are already built; both must describe the current file.
func (m Model) cursorVisualHeight(hunks []int, annotationSet map[string]bool) int {
	if m.cursorOnFileAnnotationLine() {
		return m.wrappedAnnotationLineCount(annotKeyFile, -1)
	}
	if m.nav.diffCursor < 0 || m.nav.diffCursor >= len(m.file.lines) {
		return 1
	}
	dl := m.file.lines[m.nav.diffCursor]
	if m.annot.cursorOnAnnotation {
		if dl.ChangeType == diff.ChangeDivider {
			return 1
		}
		return m.wrappedAnnotationLineCount(m.annotationKey(m.diffLineNum(dl), string(dl.ChangeType)), m.nav.diffCursor)
	}
	return m.hunkLineHeight(m.nav.diffCursor, hunks, annotationSet)
}
