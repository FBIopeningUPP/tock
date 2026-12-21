package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// hitStore holds the clickable regions of the last painted frame. It is a
// pointer so the value-receiver View can publish them to the live model.
type hitStore struct {
	list []hit
}

// hit is a clickable rectangle in absolute terminal coordinates.
type hit struct {
	x, y, w, h int
	id         string
}

// block is a rectangular piece of rendered UI plus its clickable regions,
// stored relative to the block's own top-left corner so blocks compose.
type block struct {
	lines []string
	w, h  int
	hits  []hit
}

func newBlock() block { return block{} }

func textBlock(s string) block {
	lines := strings.Split(s, "\n")
	w := 0
	for _, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			w = lw
		}
	}
	return block{lines: lines, w: w, h: len(lines)}
}

func (b block) render() string { return strings.Join(b.lines, "\n") }

func (b block) withHit(x, y, w, h int, id string) block {
	b.hits = append(b.hits, hit{x: x, y: y, w: w, h: h, id: id})
	return b
}

// padRight pads every line to width with spaces so joins stay aligned.
func (b block) padRight(w int) block {
	out := make([]string, len(b.lines))
	for i, l := range b.lines {
		if gap := w - lipgloss.Width(l); gap > 0 {
			out[i] = l + strings.Repeat(" ", gap)
		} else {
			out[i] = l
		}
	}
	b.lines = out
	b.w = w
	return b
}

func (b block) padBottom(h int) block {
	for len(b.lines) < h {
		b.lines = append(b.lines, strings.Repeat(" ", b.w))
	}
	b.h = len(b.lines)
	return b
}

// padBottomLines grows a block to h lines with blank rows.
func (b block) padBottomLines(h int) block {
	if b.w == 0 {
		b.w = 1
	}
	blank := strings.Repeat(" ", b.w)
	for len(b.lines) < h {
		b.lines = append(b.lines, blank)
	}
	b.h = len(b.lines)
	return b
}

func (b block) padTop(h int) block {
	blank := strings.Repeat(" ", b.w)
	pre := make([]string, 0, h)
	for i := 0; i < h; i++ {
		pre = append(pre, blank)
	}
	b.lines = append(pre, b.lines...)
	b.h = len(b.lines)
	return b
}

// clip keeps at most h lines and w columns.
func (b block) clip(w, h int) block {
	if len(b.lines) > h {
		b.lines = b.lines[:h]
	}
	if w > 0 {
		for i, l := range b.lines {
			if lipgloss.Width(l) > w {
				b.lines[i] = truncateANSI(l, w)
			}
		}
		b.w = minInt(b.w, w)
	}
	b.h = len(b.lines)
	return b
}

// joinH places blocks side by side, shifting hit rectangles right.
func joinH(gap int, blocks ...block) block {
	height := 0
	width := 0
	for _, b := range blocks {
		height = maxInt(height, b.h)
		width += b.w
	}
	width += gap * maxInt(len(blocks)-1, 0)

	rows := make([]string, height)
	var hits []hit
	x := 0
	for i, b := range blocks {
		b = b.padBottom(height)
		for r := 0; r < height; r++ {
			line := b.lines[r]
			rows[r] += line
			if gapW := b.w - lipgloss.Width(line); gapW > 0 {
				rows[r] += strings.Repeat(" ", gapW)
			}
		}
		for _, h := range b.hits {
			h.x += x
			hits = append(hits, h)
		}
		x += b.w + gap
		if i < len(blocks)-1 {
			for r := 0; r < height; r++ {
				rows[r] += strings.Repeat(" ", gap)
			}
		}
	}
	return block{lines: rows, w: width, h: height, hits: hits}
}

// joinV stacks blocks, shifting hit rectangles down.
func joinV(blocks ...block) block {
	var lines []string
	var hits []hit
	width := 0
	y := 0
	for _, b := range blocks {
		lines = append(lines, b.lines...)
		for _, h := range b.hits {
			h.y += y
			hits = append(hits, h)
		}
		y += b.h
		width = maxInt(width, b.w)
	}
	out := block{lines: lines, w: width, h: len(lines), hits: hits}
	return out.padRight(width)
}

func (b block) at(x, y int) block {
	out := b
	out.hits = make([]hit, len(b.hits))
	for i, h := range b.hits {
		h.x += x
		h.y += y
		out.hits[i] = h
	}
	return out
}

func hitAt(hits []hit, x, y int) (string, bool) {
	for _, h := range hits {
		if x >= h.x && x < h.x+h.w && y >= h.y && y < h.y+h.h {
			return h.id, true
		}
	}
	return "", false
}

// truncateANSI cuts a styled string to w visible cells, keeping escapes.
func truncateANSI(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	// Walk runes, treating escape sequences as zero width.
	var out strings.Builder
	visible := 0
	inEscape := false
	for _, r := range s {
		if inEscape {
			out.WriteRune(r)
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		if r == 0x1b {
			inEscape = true
			out.WriteRune(r)
			continue
		}
		if visible >= w {
			break
		}
		out.WriteRune(r)
		visible++
	}
	if strings.Contains(s, "\x1b") {
		out.WriteString("\x1b[0m")
	}
	return out.String()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
