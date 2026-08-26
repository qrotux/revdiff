package style

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// SanitizeFilenameForDisplay strips characters that would break or spoof
// header and status-bar layout: C0/C1 controls, DEL, invalid UTF-8 replacement
// runes, and Unicode format/bidi controls. POSIX permits control bytes in file
// names, so every path-rendering surface must apply this before measuring or
// rendering a filename to preserve the single-row header invariant.
func SanitizeFilenameForDisplay(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r == 0x7F, r >= 0x80 && r <= 0x9F:
			return -1
		case r == utf8.RuneError:
			return -1
		case r >= 0x200B && r <= 0x200F: // ZWSP, ZWNJ, ZWJ, LRM, RLM
			return -1
		case r >= 0x202A && r <= 0x202E: // bidi overrides + embeddings
			return -1
		case r >= 0x2066 && r <= 0x2069: // bidi isolates
			return -1
		case r == 0xFEFF: // BOM / ZWNBSP
			return -1
		}
		return r
	}, s)
}

// FormatCount renders a line count compactly for the file tree counters:
// exact up to 999, then thousands ("1.2k", "12k", "999k"), then millions.
func FormatCount(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 999500:
		return formatScaled(float64(n)/1e3, "k")
	default:
		return formatScaled(float64(n)/1e6, "m")
	}
}

// formatScaled renders v with one decimal under 10 ("1.2"), whole numbers
// above ("12", "999"), dropping a trailing ".0".
func formatScaled(v float64, suffix string) string {
	s := strconv.FormatFloat(v, 'f', 1, 64)
	if len(s) > 3 { // "10.0" and up: the decimal no longer adds precision
		s = strconv.FormatFloat(v, 'f', 0, 64)
	} else {
		s = strings.TrimSuffix(s, ".0")
	}
	return s + suffix
}

// TruncateLeftToWidth left-truncates s with a leading "…" so it fits in
// budget visual columns, preserving the meaningful end.
func TruncateLeftToWidth(s string, budget int) string {
	if lipgloss.Width(s) <= budget {
		return s
	}
	if budget <= 0 {
		return ""
	}
	if budget == 1 {
		return "…"
	}
	tailBudget := budget - 1 // 1 cell for the leading "…"
	runes := []rune(s)
	width, cutIdx := 0, len(runes)
	for i, r := range slices.Backward(runes) {
		runeWidth := runewidth.RuneWidth(r)
		if width+runeWidth > tailBudget {
			break
		}
		width += runeWidth
		cutIdx = i
	}
	return "…" + string(runes[cutIdx:])
}

// FormatCounts renders the plain file-tree counter suffix, omitting a zero
// side: " +A/-R", " +A", " -R", or " =" when the file changed no lines
// (a mode-only change).
func FormatCounts(adds, removes int) string {
	switch {
	case adds > 0 && removes > 0:
		return " +" + FormatCount(adds) + "/-" + FormatCount(removes)
	case adds > 0:
		return " +" + FormatCount(adds)
	case removes > 0:
		return " -" + FormatCount(removes)
	default:
		return " ="
	}
}
