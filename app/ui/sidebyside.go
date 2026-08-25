package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/umputun/revdiff/app/diff"
	"github.com/umputun/revdiff/app/ui/style"
)

// side-by-side view: a presentation layer over the unified diff, not a second
// data source. This file maps m.file.lines onto visual rows with a left (old)
// and a right (new) half; the cursor, annotations, search, hunk navigation and
// the -o output keep working in diff-line space.

// sideBySideHalf identifies a half of a side-by-side row.
type sideBySideHalf int

const (
	sideBySideOld sideBySideHalf = iota // left half, the old version
	sideBySideNew                       // right half, the current branch
)

// sideBySideFiller marks a half with no diff line behind it, rendered blank.
const sideBySideFiller = -1

// sideBySideRow is one visual row: the diff line shown in each half. Context
// and divider lines show in both halves, so both indices hold the same value.
type sideBySideRow struct {
	oldIdx int
	newIdx int
}

// sideBySideState holds side-by-side runtime state. The user-facing on/off flag lives
// on modeState with the other view toggles; what is here is derived from the
// current file (rows, rowOfLine) or transient (hint, stickySide).
type sideBySideState struct {
	hint       string          // transient status-bar message, cleared on the next key press
	rows       []sideBySideRow // visual row table for the current file
	rowOfLine  []int           // diff-line index → index into rows
	stickySide sideBySideHalf  // half j/k prefers when stepping through rows that offer both
	hasChanges bool            // current file carries at least one add/remove line
}

// sideBySideActive reports whether the side-by-side layout is in force — the gate
// every primitive branches on. wrap and collapsed are re-checked here, not just at
// the toggle, so a path that enables them without going through the toggle cannot
// leave the row math live. A file with no add/remove lines stays unified: two
// identical halves at half width help nobody.
func (m Model) sideBySideActive() bool {
	return m.modes.sideBySide && !m.modes.wrap && !m.modes.collapsed.enabled && m.sideBySide.hasChanges
}

// rebuildSideBySideRows recomputes the row table. Must be called wherever
// m.file.lines is replaced — the table must never outlive the lines it indexes.
func (m *Model) rebuildSideBySideRows() {
	m.sideBySide.rows, m.sideBySide.rowOfLine = buildSideBySideRows(m.file.lines)
	m.sideBySide.stickySide = sideBySideOld
	m.sideBySide.hasChanges = false
	for _, dl := range m.file.lines {
		if isSideBySideChange(dl.ChangeType) {
			m.sideBySide.hasChanges = true
			break
		}
	}
}

// buildSideBySideRows lays the unified diff out as side-by-side rows and returns
// the rows plus the diff-line index → row mapping.
//
// A change run — a maximal stretch of add/remove lines — pairs its removes with
// its adds positionally: the i-th remove opposite the i-th add, filler rows for
// the longer side's remainder. Pairing is positional on purpose: content-based
// pairing (worddiff.PairLines) can return crossing pairs, which cannot be laid
// out as rows. Intra-line highlighting is unaffected — it is computed in
// diff-line space and travels with the line.
func buildSideBySideRows(lines []diff.DiffLine) (rows []sideBySideRow, rowOfLine []int) {
	rowOfLine = make([]int, len(lines))
	for i := 0; i < len(lines); {
		if !isSideBySideChange(lines[i].ChangeType) {
			rowOfLine[i] = len(rows)
			rows = append(rows, sideBySideRow{oldIdx: i, newIdx: i})
			i++
			continue
		}

		// collect the run's removes and adds; the split does not depend on
		// removes being emitted before adds
		var removes, adds []int
		end := i
		for ; end < len(lines) && isSideBySideChange(lines[end].ChangeType); end++ {
			if lines[end].ChangeType == diff.ChangeRemove {
				removes = append(removes, end)
				continue
			}
			adds = append(adds, end)
		}

		paired := min(len(removes), len(adds))
		for k := range paired {
			rowOfLine[removes[k]] = len(rows)
			rowOfLine[adds[k]] = len(rows)
			rows = append(rows, sideBySideRow{oldIdx: removes[k], newIdx: adds[k]})
		}
		for _, idx := range removes[paired:] {
			rowOfLine[idx] = len(rows)
			rows = append(rows, sideBySideRow{oldIdx: idx, newIdx: sideBySideFiller})
		}
		for _, idx := range adds[paired:] {
			rowOfLine[idx] = len(rows)
			rows = append(rows, sideBySideRow{oldIdx: sideBySideFiller, newIdx: idx})
		}
		i = end
	}
	return rows, rowOfLine
}

// isSideBySideChange reports whether a change type takes part in remove/add
// pairing; context and divider lines occupy both halves of their row.
func isSideBySideChange(ct diff.ChangeType) bool {
	return ct == diff.ChangeAdd || ct == diff.ChangeRemove
}

// sideBySideRowOf returns the row index holding the diff line at idx. Out-of-range
// indices report the row past the last one, so a caller can express the height
// of a trailing stretch as a difference of row tops.
func (m Model) sideBySideRowOf(idx int) int {
	if idx < 0 || idx >= len(m.sideBySide.rowOfLine) {
		return len(m.sideBySide.rows)
	}
	return m.sideBySide.rowOfLine[idx]
}

// sideBySideRowAnnotationRows returns the number of annotation rows rendered below
// row r. Both halves' blocks hang below the shared row, so the count covers the
// row, not one line.
func (m Model) sideBySideRowAnnotationRows(r int, annotationSet map[string]bool) int {
	if r < 0 || r >= len(m.sideBySide.rows) {
		return 0
	}
	row := m.sideBySide.rows[r]
	rows := 0
	if row.oldIdx != sideBySideFiller {
		rows += m.lineAnnotationRows(row.oldIdx, annotationSet)
	}
	if row.newIdx != sideBySideFiller && row.newIdx != row.oldIdx {
		rows += m.lineAnnotationRows(row.newIdx, annotationSet)
	}
	return rows
}

// sideBySideRowTop returns the first visual row of side-by-side row r, relative to the
// top of the diff lines (the file-level annotation header is added by
// lineRowStart). r == len(rows) returns the total height of all rows.
func (m Model) sideBySideRowTop(r int, annotationSet map[string]bool) int {
	r = min(max(r, 0), len(m.sideBySide.rows))
	y := r // every row is exactly one diff row tall: wrap is off in this mode
	for i := range r {
		y += m.sideBySideRowAnnotationRows(i, annotationSet)
	}
	return y
}

// sideBySideLineOnSide returns the diff line shown on the requested half of row r,
// falling back to the other half when that side is filler.
func (m Model) sideBySideLineOnSide(r int, side sideBySideHalf) int {
	if r < 0 || r >= len(m.sideBySide.rows) {
		return -1
	}
	row := m.sideBySide.rows[r]
	primary, fallback := row.oldIdx, row.newIdx
	if side == sideBySideNew {
		primary, fallback = row.newIdx, row.oldIdx
	}
	if primary != sideBySideFiller {
		return primary
	}
	return fallback
}

// sideBySideHalfOf returns the half the diff line at idx is rendered on. A context
// or divider line reports the left one; the cursor's half is stickySide instead.
func (m Model) sideBySideHalfOf(idx int) sideBySideHalf {
	r := m.sideBySideRowOf(idx)
	if r >= len(m.sideBySide.rows) {
		return sideBySideOld
	}
	if m.sideBySide.rows[r].oldIdx == idx {
		return sideBySideOld
	}
	return sideBySideNew
}

// sideBySideAnnotationRowOffset returns how many rows separate the top of a line's
// row from that line's own annotation block: the shared diff row, plus the left
// half's block when the line is on the right half.
func (m Model) sideBySideAnnotationRowOffset(idx int, annotationSet map[string]bool) int {
	r := m.sideBySideRowOf(idx)
	if r >= len(m.sideBySide.rows) {
		return 1
	}
	row := m.sideBySide.rows[r]
	offset := 1
	if row.newIdx == idx && row.oldIdx != sideBySideFiller && row.oldIdx != idx {
		offset += m.lineAnnotationRows(row.oldIdx, annotationSet)
	}
	return offset
}

// sideBySideLineAtRow maps a content row back to a diff-line index, the
// side-by-side counterpart of visualRowToDiffLine. side decides which half an
// ambiguous row resolves to; a row inside an annotation block resolves to the
// block's owning line regardless of side.
func (m Model) sideBySideLineAtRow(row int, side sideBySideHalf, annotationSet map[string]bool) (idx int, onAnnotation bool) {
	if len(m.sideBySide.rows) == 0 {
		return m.nav.diffCursor, false
	}

	fileRows := m.fileAnnotationRows()
	if fileRows > 0 && row < fileRows {
		return -1, false
	}
	if row < fileRows {
		return m.sideBySideLineOnSide(0, side), false // above the top, no file annotation
	}

	y := fileRows
	for r := range m.sideBySide.rows {
		h := 1 + m.sideBySideRowAnnotationRows(r, annotationSet)
		if row < y+h {
			return m.sideBySideResolveRowOffset(r, row-y, side, annotationSet)
		}
		y += h
	}
	return m.sideBySideLineOnSide(len(m.sideBySide.rows)-1, side), false
}

// sideBySideResolveRowOffset resolves a row-relative offset within row r. Offset 0 is
// the diff row itself; the offsets below it walk the annotation blocks in render
// order, left half first.
func (m Model) sideBySideResolveRowOffset(r, offset int, side sideBySideHalf, annotationSet map[string]bool) (idx int, onAnnotation bool) {
	if offset <= 0 {
		return m.sideBySideLineOnSide(r, side), false
	}
	row := m.sideBySide.rows[r]
	offset-- // step past the diff row onto the annotation block(s)
	if row.oldIdx != sideBySideFiller {
		n := m.lineAnnotationRows(row.oldIdx, annotationSet)
		if offset < n {
			return row.oldIdx, true
		}
		offset -= n
	}
	if row.newIdx != sideBySideFiller && row.newIdx != row.oldIdx {
		if offset < m.lineAnnotationRows(row.newIdx, annotationSet) {
			return row.newIdx, true
		}
	}
	return m.sideBySideLineOnSide(r, side), false
}

// sideBySideSeparatorWidth is the column the divider glyph between the two halves takes.
const sideBySideSeparatorWidth = 1

// sideBySideHalfWidths returns the content column budget of each half; the left
// half takes the odd column. The row's full shape is
// cursor(1) + left + separator(1) + cursor(1) + right, totalling
// diffContentWidth()+1 — the same budget renderDiffLine spends on cursor(1) + content.
func (m Model) sideBySideHalfWidths() (left, right int) {
	avail := m.diffContentWidth() - sideBySideSeparatorWidth - 1 // the right half's cursor cell
	avail = max(avail, 2)
	return avail/2 + avail%2, avail / 2
}

// renderSideBySide mirrors renderDiff — same annotation header, block cache and
// builder pre-sizing — but iterates rows, so a cached block covers both halves
// and the annotation rows below them.
func (m Model) renderSideBySide() string {
	m.search.matchSet = m.buildSearchMatchSet()

	annotationMap, fileComment := m.buildAnnotationMap()
	var b strings.Builder
	m.renderFileAnnotationHeader(&b, fileComment)

	m.renderCache.rebase(m.globalRenderKey(), len(m.sideBySide.rows))
	if n := m.renderCache.lastLen; n > 0 {
		b.Grow(n)
	}
	leftW, rightW := m.sideBySideHalfWidths()
	for r, row := range m.sideBySide.rows {
		flags := m.sideBySideRowRenderFlags(row, annotationMap)
		if block, ok := m.renderCache.get(r, flags); ok {
			b.WriteString(block)
			continue
		}
		var rb strings.Builder
		m.renderSideBySideRow(&rb, row, leftW, rightW)
		m.renderSideBySideAnnotations(&rb, row, annotationMap)
		block := rb.String()
		m.renderCache.put(r, flags, block)
		b.WriteString(block)
	}
	m.renderCache.lastLen = b.Len()
	return b.String()
}

// sideBySideRowRenderFlags collects the per-line render state of both halves.
// A filler half contributes the zero value.
func (m Model) sideBySideRowRenderFlags(row sideBySideRow, annotationMap map[annotLineKey]string) blockFlags {
	var flags blockFlags
	if row.oldIdx != sideBySideFiller {
		flags.old = m.lineRenderFlags(row.oldIdx, annotationMap)
	}
	if row.newIdx != sideBySideFiller && row.newIdx != row.oldIdx {
		flags.new = m.lineRenderFlags(row.newIdx, annotationMap)
		return flags
	}
	if flags.old.cursor {
		flags.cursorSide = m.sideBySide.stickySide // both halves are one line, only one draws the bar
	}
	return flags
}

// renderSideBySideRow writes one row: the two halves with the separator between
// them. A divider spans the full width instead — a skipped region belongs to
// neither version in particular.
func (m Model) renderSideBySideRow(b *strings.Builder, row sideBySideRow, leftW, rightW int) {
	if row.oldIdx != sideBySideFiller && row.oldIdx == row.newIdx &&
		m.file.lines[row.oldIdx].ChangeType == diff.ChangeDivider {
		m.renderDiffLine(b, row.oldIdx, m.file.lines[row.oldIdx])
		return
	}
	b.WriteString(m.renderSideBySideHalf(row, sideBySideOld, leftW))
	b.WriteString(m.sideBySideSeparator())
	b.WriteString(m.renderSideBySideHalf(row, sideBySideNew, rightW))
	b.WriteString("\n")
}

// sideBySideHalfHasCursor reports whether this half draws the cursor bar. On a
// context or divider row both halves are the same line and isCursorLine is true
// for either, so stickySide breaks the tie — one bar, not two.
func (m Model) sideBySideHalfHasCursor(row sideBySideRow, side sideBySideHalf) bool {
	idx := row.oldIdx
	if side == sideBySideNew {
		idx = row.newIdx
	}
	if idx == sideBySideFiller || !m.isCursorLine(idx) {
		return false
	}
	if row.oldIdx != row.newIdx {
		return true
	}
	return m.sideBySide.stickySide == side
}

// renderSideBySideHalf renders one half of a row: cursor cell, gutters and
// content, padded to width. The cursor highlight is per half, not per row: on a
// paired remove/add row the bar marks which line an annotation would attach to.
func (m Model) renderSideBySideHalf(row sideBySideRow, side sideBySideHalf, width int) string {
	idx := row.oldIdx
	if side == sideBySideNew {
		idx = row.newIdx
	}
	cursor := " "
	if m.sideBySideHalfHasCursor(row, side) {
		cursor = m.renderer.DiffCursor(m.cfg.noColors)
	}
	if idx == sideBySideFiller {
		return m.sideBySidePadHalf(cursor+m.extendLineBgTo("", m.resolver.Color(style.ColorKeyDiffPaneBg), width), width)
	}

	dl := m.file.lines[idx]
	numGutter, blameGutter := m.sideBySideHalfGutters(dl, side)
	contentW := width - lipgloss.Width(numGutter) - lipgloss.Width(blameGutter) - m.sideBySideRightPad(side)

	_, textContent, hasHighlight := m.prepareLineContent(idx, dl)
	textContent = m.applyIntraLineHighlight(idx, dl.ChangeType, textContent)
	content := m.styleDiffContent(dl.ChangeType, m.linePrefix(dl.ChangeType), textContent, hasHighlight, m.search.matchSet[idx])
	content = m.applyHorizontalScrollTo(content, m.resolver.IndicatorBg(dl.ChangeType), contentW)
	content = m.extendLineBgTo(content, m.resolver.LineBg(dl.ChangeType), contentW)

	return m.sideBySidePadHalf(cursor+numGutter+blameGutter+content, width)
}

// sideBySideRightPad returns the columns a half must keep free at its right edge.
// The left half needs one: applyHorizontalScroll draws its `»` overflow marker
// one column PAST the width it was given, and without a reserved column the
// marker pushes the separator right. Reserved unconditionally, not only on
// overflow — a budget that changed with the marker would make the separator
// jitter as the cursor scrolls. The right half already has the pane's own right
// padding after it.
func (m Model) sideBySideRightPad(side sideBySideHalf) int {
	if side == sideBySideOld {
		return 1
	}
	return 0
}

// sideBySidePadHalf pads a rendered half out to its full column budget, cursor
// cell included. extendLineBgTo pads only when the line has a background, so a
// context row or a --no-colors row would come back short — and a short left half
// moves the separator.
func (m Model) sideBySidePadHalf(half string, width int) string {
	if pad := width + 1 - lipgloss.Width(half); pad > 0 {
		return half + strings.Repeat(" ", pad)
	}
	return half
}

// sideBySideHalfGutters returns the gutters for one half: old line numbers on
// the left, new on the right. The blame gutter is on the new half only — blame
// describes the current file.
func (m Model) sideBySideHalfGutters(dl diff.DiffLine, side sideBySideHalf) (numGutter, blameGutter string) {
	if m.modes.lineNumbers {
		num := dl.NewNum
		if side == sideBySideOld {
			num = dl.OldNum
		}
		col := strings.Repeat(" ", m.file.lineNumWidth)
		if num > 0 && dl.ChangeType != diff.ChangeDivider {
			col = fmt.Sprintf("%*d", m.file.lineNumWidth, num)
		}
		numGutter = m.resolver.Style(style.StyleKeyLineNumber).Render(" " + col)
	}
	if side == sideBySideNew && m.hasBlameGutter() {
		blameGutter = m.blameGutter(dl, m.blameNow)
	}
	return numGutter, blameGutter
}

// sideBySideSeparator renders the divider between the two halves via raw ANSI —
// a lipgloss render would emit a full reset and drop the pane background on the
// column.
func (m Model) sideBySideSeparator() string {
	bg := m.resolver.Color(style.ColorKeyDiffPaneBg)
	muted := m.resolver.Color(style.ColorKeyMutedFg)
	var b strings.Builder
	if bg != "" {
		b.WriteString(string(bg))
	}
	if muted != "" {
		b.WriteString(string(muted))
	}
	b.WriteString("│")
	if muted != "" {
		b.WriteString(string(style.ResetFg))
	}
	if bg != "" {
		b.WriteString("\033[49m")
	}
	return b.String()
}

// annotHalf reports which half an annotation block for diff line idx is confined
// to, and whether it is confined at all. A context line is the same line on both
// halves, so — like a divider row — its block spans the pane instead: confining it
// to one half would make it jump sides as stickySide moves.
func (m Model) annotHalf(idx int) (sideBySideHalf, bool) {
	if idx < 0 || !m.sideBySideActive() {
		return sideBySideOld, false
	}
	r := m.sideBySideRowOf(idx)
	if r >= len(m.sideBySide.rows) || m.sideBySide.rows[r].oldIdx == m.sideBySide.rows[r].newIdx {
		return sideBySideOld, false
	}
	return m.sideBySideHalfOf(idx), true
}

// sideBySideAnnotationRow lays one already-styled annotation row out inside its
// half, mirroring renderSideBySideRow: cursor cell, the row padded to the half's
// budget, the separator in its own column, and pane background across the other
// half.
func (m Model) sideBySideAnnotationRow(cursor, row string, side sideBySideHalf) string {
	leftW, rightW := m.sideBySideHalfWidths()
	bg := m.resolver.Color(style.ColorKeyDiffPaneBg)
	half := func(content string, width int, c string) string {
		return m.sideBySidePadHalf(c+m.extendLineBgTo(content, bg, width), width)
	}
	if side == sideBySideOld {
		return half(row, leftW, cursor) + m.sideBySideSeparator() + half("", rightW, " ")
	}
	return half("", leftW, " ") + m.sideBySideSeparator() + half(row, rightW, cursor)
}

// renderSideBySideAnnotations writes the annotation blocks hanging below a row,
// left half first, each inside the half its line is on. The order is the contract
// sideBySideAnnotationRowOffset and sideBySideResolveRowOffset compute against.
func (m Model) renderSideBySideAnnotations(b *strings.Builder, row sideBySideRow, annotationMap map[annotLineKey]string) {
	if row.oldIdx != sideBySideFiller {
		m.renderAnnotationOrInput(b, row.oldIdx, annotationMap)
	}
	if row.newIdx != sideBySideFiller && row.newIdx != row.oldIdx {
		m.renderAnnotationOrInput(b, row.newIdx, annotationMap)
	}
}

// sideBySideMinPaneWidth is the narrowest pane the split is worth showing in;
// below it the toggle refuses instead.
const sideBySideMinPaneWidth = 100

// toggleSideBySide switches the diff between the unified and side-by-side
// layouts. When the current state cannot support the split (wrap, collapsed,
// narrow terminal, no changes) it leaves the mode alone and reports why through
// a transient hint — a toggle that silently does nothing reads as a broken key.
// Focus-independent like toggleCompactMode: reviewing usually starts with the
// tree focused, and requiring a Tab first makes the key look dead.
func (m *Model) toggleSideBySide() {
	if m.file.name == "" {
		return
	}
	if !m.modes.sideBySide {
		if hint := m.sideBySideBlocker(); hint != "" {
			m.sideBySide.hint = hint
			return
		}
	}
	m.modes.sideBySide = !m.modes.sideBySide
	m.sideBySide.stickySide = sideBySideOld
	m.annot.cursorOnAnnotation = false
	m.resortSearchMatches() // n/N traversal order is a property of the layout
	m.invalidateRenderCaches()
	m.syncViewportToCursor()
}

// sideBySideBlocker returns the reason the split cannot be turned on right now,
// or an empty string when it can.
func (m Model) sideBySideBlocker() string {
	switch {
	case m.modes.wrap:
		return "side-by-side needs wrap off"
	case m.modes.collapsed.enabled:
		return "side-by-side needs collapsed off"
	case m.layout.width < sideBySideMinPaneWidth:
		return fmt.Sprintf("side-by-side needs a %d-column terminal", sideBySideMinPaneWidth)
	case !m.sideBySide.hasChanges:
		return "no changes to split"
	}
	return ""
}

// dropSideBySide turns the split off because a mode that cannot coexist with it
// was just switched on, and says so via a hint — the layout changes in response
// to a key that names something else entirely.
func (m *Model) dropSideBySide(because string) {
	if !m.modes.sideBySide {
		return
	}
	m.modes.sideBySide = false
	m.sideBySide.hint = "side-by-side off: " + because
	m.resortSearchMatches()
	m.invalidateRenderCaches()
}
