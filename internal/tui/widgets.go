package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

var bigFont = map[rune][]string{
	'0': {"███", "█ █", "█ █", "█ █", "███"},
	'1': {" ██", "  █", "  █", "  █", " ███"},
	'2': {"███", "  █", "███", "█  ", "███"},
	'3': {"███", "  █", "███", "  █", "███"},
	'4': {"█ █", "█ █", "███", "  █", "  █"},
	'5': {"███", "█  ", "███", "  █", "███"},
	'6': {"███", "█  ", "███", "█ █", "███"},
	'7': {"███", "  █", "  █", "  █", "  █"},
	'8': {"███", "█ █", "███", "█ █", "███"},
	'9': {"███", "█ █", "███", "  █", "███"},
	'.': {"   ", "   ", "   ", "   ", " █ "},
	':': {"   ", " █ ", "   ", " █ ", "   "},
	'h': {"█ █", "█ █", "███", "█ █", "█ █"},
	'm': {"█ █", "███", "███", "█ █", "█ █"},
	'+': {"   ", " █ ", "███", " █ ", "   "},
	'-': {"   ", "   ", "███", "   ", "   "},
	' ': {"   ", "   ", "   ", "   ", "   "},
}

// bigNumber renders a short string in five-row block glyphs, coloured with a
// left-to-right gradient.
func (t theme) bigNumber(s, from, to string) block {
	rows := make([]string, 5)
	glyphs := make([]rune, 0, len(s))
	for _, r := range s {
		if _, ok := bigFont[r]; ok {
			glyphs = append(glyphs, r)
		}
	}
	for row := 0; row < 5; row++ {
		var sb strings.Builder
		for i, g := range glyphs {
			cell := bigFont[g][row]
			f := 0.0
			if len(glyphs) > 1 {
				f = float64(i) / float64(len(glyphs)-1)
			}
			color := lerp(from, to, f)
			if row == 4 {
				color = lerp(color, "#000000", 0.15)
			}
			sb.WriteString(paint(cell, color))
			sb.WriteString(" ")
		}
		rows[row] = strings.TrimRight(sb.String(), " ")
	}
	return newBlockFromLines(rows)
}

func newBlockFromLines(lines []string) block {
	w := 0
	for _, l := range lines {
		w = maxInt(w, lipgloss.Width(l))
	}
	return block{lines: lines, w: w, h: len(lines)}
}

var eighths = []rune{'▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}

// hbar is a horizontal progress bar with a soft gradient fill.
func (t theme) hbar(fraction float64, width int, from, to string) string {
	if width <= 0 {
		return ""
	}
	fraction = math.Max(0, math.Min(1, fraction))
	filled := fraction * float64(width)
	full := int(filled)
	var sb strings.Builder
	for i := 0; i < full && i < width; i++ {
		f := 0.0
		if width > 1 {
			f = float64(i) / float64(width-1)
		}
		sb.WriteString(paint("█", lerp(from, lerp(from, "#FFFFFF", 0.22), f)))
	}
	if full < width {
		rem := filled - float64(full)
		if rem > 0.06 {
			idx := int(rem * 8)
			if idx < 1 {
				idx = 1
			}
			if idx > 8 {
				idx = 8
			}
			sb.WriteString(paint(string(eighths[idx-1]), lerp(from, to, fraction)))
			full++
		}
		for i := full; i < width; i++ {
			sb.WriteString(paint("░", "#2B313B"))
		}
	}
	return sb.String()
}

// splitBar draws total time with the AI share marked in its own colour.
func (t theme) splitBar(human, ai, width int, humanColor, aiColor string) string {
	if width <= 0 {
		return ""
	}
	total := human + ai
	if total <= 0 {
		return t.faintText(strings.Repeat("░", width))
	}
	if total > width {
		human = int(math.Round(float64(human) * float64(width) / float64(total)))
		ai = width - human
		total = width
	}
	human = maxInt(human, 0)
	ai = maxInt(ai, 0)
	used := human + ai
	rest := width - used
	var sb strings.Builder
	for i := 0; i < human; i++ {
		f := 0.0
		if width > 1 {
			f = float64(i) / float64(width-1)
		}
		sb.WriteString(paint("█", lerp(humanColor, lerp(humanColor, "#FFFFFF", 0.25), f)))
	}
	for i := 0; i < ai; i++ {
		sb.WriteString(paint("▓", aiColor))
	}
	if rest > 0 {
		sb.WriteString(t.faintText(strings.Repeat("░", rest)))
	}
	return sb.String()
}

// histogram draws daily values as columns, each a few cells wide.
func (t theme) histogram(values []float64, width, height int, from, to, accent string) block {
	if width <= 0 || height <= 0 || len(values) == 0 {
		return newBlockFromLines(nil)
	}
	// Long series are summed into at most `width` buckets, so a year of days
	// still reads as a chart of the columns on screen.
	if len(values) > width {
		size := (len(values) + width - 1) / width
		bucketed := make([]float64, 0, width)
		for i := 0; i < len(values); i += size {
			end := minInt(i+size, len(values))
			sum := 0.0
			for _, v := range values[i:end] {
				sum += v
			}
			bucketed = append(bucketed, sum)
		}
		values = bucketed
	}
	n := len(values)
	colW := width / n
	if colW < 1 {
		colW = 1
	}
	gap := 0
	if colW >= 3 {
		gap = 1
	}
	maxV := 0.0
	for _, v := range values {
		if v > maxV {
			maxV = v
		}
	}
	if maxV == 0 {
		maxV = 1
	}
	rows := make([]string, height)
	for row := height - 1; row >= 0; row-- {
		var sb strings.Builder
		for i, v := range values {
			frac := v / maxV
			fill := frac * float64(height)
			level := fill - float64(height-1-row)
			color := lerp(from, to, frac)
			cell := strings.Repeat(" ", colW)
			switch {
			case level >= 1:
				cell = paint(strings.Repeat("█", colW), color)
			case level > 0.45:
				cell = paint(strings.Repeat("▄", colW), color)
			case level > 0:
				cell = paint(strings.Repeat("▁", colW), lerp(color, "#000000", 0.4))
			}
			sb.WriteString(cell)
			if gap > 0 && i < n-1 {
				sb.WriteString(strings.Repeat(" ", gap))
			}
		}
		rows[row] = sb.String()
	}
	return newBlockFromLines(rows)
}

// stackedHistogram draws one column per day, splitting human (bottom) from AI
// (top) time so the AI share reads at a glance.
func (t theme) stackedHistogram(human, ai []float64, width, height int, humanColor, aiColor string) block {
	n := len(human)
	if n == 0 || width <= 0 || height <= 0 {
		return newBlockFromLines(nil)
	}
	colW := width / n
	if colW < 1 {
		colW = 1
	}
	gap := 0
	if colW >= 3 {
		gap = 1
	}
	maxV := 0.0
	for i := range human {
		maxV = maxFloat(maxV, human[i]+ai[i])
	}
	if maxV == 0 {
		maxV = 1
	}
	rows := make([]string, height)
	for row := height - 1; row >= 0; row-- {
		var sb strings.Builder
		for i := 0; i < n; i++ {
			totalH := (human[i] + ai[i]) / maxV * float64(height)
			aiH := ai[i] / maxV * float64(height)
			cellTop := float64(height - row)        // top edge of this cell in "hours" units
			cellBottom := float64(height - row - 1) // bottom edge
			fill := 0.0
			if totalH >= cellTop {
				fill = 1
				if totalH < cellTop && totalH > cellBottom {
					fill = totalH - cellBottom
				}
			} else if totalH > cellBottom {
				fill = totalH - cellBottom
			}
			color := humanColor
			if aiH+0 >= cellBottom+1 {
				color = aiColor
			}
			var cell string
			switch {
			case fill >= 1:
				cell = strings.Repeat("█", colW)
			case fill > 0.55:
				cell = strings.Repeat("▄", colW)
			case fill > 0.1:
				cell = strings.Repeat("▁", colW)
			default:
				cell = strings.Repeat(" ", colW)
			}
			if cell == strings.Repeat(" ", colW) {
				sb.WriteString(cell)
			} else {
				sb.WriteString(paint(cell, color))
			}
			if gap > 0 && i < n-1 {
				sb.WriteString(" ")
			}
		}
		rows[row] = sb.String()
	}
	return newBlockFromLines(rows)
}

// sparkline renders a compact braille trend.
func (t theme) sparkline(values []float64, width int, color string) string {
	if width <= 0 || len(values) == 0 {
		return ""
	}
	if len(values) > width*2 {
		values = values[len(values)-width*2:]
	}
	maxV := 0.0
	for _, v := range values {
		if v > maxV {
			maxV = v
		}
	}
	if maxV == 0 {
		return t.faintText(strings.Repeat("·", minInt(width, len(values))))
	}
	dots := make([]byte, width)
	levels := 4
	for i, v := range values {
		lvl := int(math.Round(float64(levels) * v / maxV))
		if lvl <= 0 {
			lvl = 1
		}
		if lvl > levels {
			lvl = levels
		}
		col := i / 2
		if col >= width {
			break
		}
		bit := i % 2
		for r := 0; r < lvl; r++ {
			dots[col] |= brailleBit(bit, 3-r)
		}
	}
	var sb strings.Builder
	for i, d := range dots {
		if d == 0 {
			sb.WriteString(t.faintText(" "))
			continue
		}
		f := float64(i) / float64(maxInt(width-1, 1))
		sb.WriteString(paint(string(rune(0x2800+int(d))), lerp(color, t.Accent2, f)))
	}
	return sb.String()
}

func brailleBit(x, y int) byte {
	if x < 0 || x > 1 || y < 0 || y > 3 {
		return 0
	}
	bits := [4][2]byte{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}
	return bits[y][x]
}

// chartSeries is one line in a braille chart.
type chartSeries struct {
	Values []float64
	Color  string
	Dashed bool
}

// brailleChart plots up to three series on shared axes.
func (t theme) brailleChart(series []chartSeries, width, height int, maxV float64) block {
	if width <= 0 || height <= 0 {
		return newBlockFromLines(nil)
	}
	dotsW, dotsH := width*2, height*4
	grid := make([][]byte, width)
	for i := range grid {
		grid[i] = make([]byte, height)
	}
	if maxV <= 0 {
		maxV = 1
	}
	n := 0
	for _, s := range series {
		if len(s.Values) > n {
			n = len(s.Values)
		}
	}
	plot := func(values []float64, color string, dashed bool) {
		if len(values) == 0 {
			return
		}
		prevX, prevY := -1, -1
		for px := 0; px < dotsW; px++ {
			idx := 0
			if n > 1 {
				idx = px * (n - 1) / maxInt(dotsW-1, 1)
			}
			v := values[minInt(idx, len(values)-1)]
			if math.IsNaN(v) {
				prevX, prevY = -1, -1
				continue
			}
			frac := math.Max(0, math.Min(1, v/maxV))
			py := dotsH - 1 - int(math.Round(frac*float64(dotsH-1)))
			if dashed && px%3 == 2 {
				prevX, prevY = px, py
				continue
			}
			if prevX >= 0 {
				steps := px - prevX
				for s := 1; s <= steps; s++ {
					x := prevX + s
					y := prevY + int(math.Round(float64(py-prevY)*float64(s)/float64(steps)))
					putDot(grid, x, y, dotsW, dotsH, color)
				}
			} else {
				putDot(grid, px, py, dotsW, dotsH, color)
			}
			prevX, prevY = px, py
		}
	}
	// Paint cheapest series last so the primary line wins.
	for i := len(series) - 1; i >= 0; i-- {
		plot(series[i].Values, series[i].Color, series[i].Dashed)
	}
	rows := make([]string, 0, height)
	for row := 0; row < height; row++ {
		var sb strings.Builder
		for col := 0; col < width; col++ {
			cell := grid[col][row]
			if cell == 0 {
				sb.WriteString(" ")
				continue
			}
			ch := rune(0x2800 + int(cell))
			sb.WriteString(string(ch))
		}
		rows = append(rows, sb.String())
	}
	return newBlockFromLines(rows)
}

func putDot(grid [][]byte, x, y, dotsW, dotsH int, color string) {
	if x < 0 || y < 0 || x >= dotsW || y >= dotsH {
		return
	}
	col := x / 2
	row := y / 4
	if col >= len(grid) || row >= len(grid[col]) {
		return
	}
	grid[col][row] |= brailleBit(x%2, y%4)
}

var heatRamp = []string{"#1B1F27", "#3A2A55", "#6B3AA6", "#9B4BD6", "#BF5AF2", "#E9A8FF"}

// heatmap renders a GitHub-style calendar of daily hours.
func (t theme) heatmap(days map[string]float64, from, to time.Time, weeks int, loc *time.Location) block {
	if weeks <= 0 || weeks > 53 {
		weeks = 18
	}
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc)
	// Align to the end of the week containing `to` so columns are full weeks.
	weekEnd := end.AddDate(0, 0, 6-int(end.Weekday()))
	start := weekEnd.AddDate(0, 0, -7*(weeks-1)-6)
	start = start.AddDate(0, 0, -((int(start.Weekday()) + 7) % 7))

	vals := make([]float64, 0, weeks*7)
	maxV := 0.0
	for i := 0; i < weeks*7; i++ {
		d := start.AddDate(0, 0, i)
		v := days[d.Format("2006-01-02")]
		vals = append(vals, v)
		if v > maxV {
			maxV = v
		}
	}
	levels := func(v float64) int {
		if v <= 0 || maxV == 0 {
			return 0
		}
		f := v / maxV
		switch {
		case f > 0.8:
			return 5
		case f > 0.6:
			return 4
		case f > 0.4:
			return 3
		case f > 0.2:
			return 2
		default:
			return 1
		}
	}

	monthRow := make([]rune, weeks)
	for w := range monthRow {
		monthRow[w] = ' '
	}
	lastLabelEnd := -99
	for w := 0; w < weeks; w++ {
		d := start.AddDate(0, 0, w*7)
		if d.Day() > 7 || w-lastLabelEnd < 3 {
			continue
		}
		label := []rune(d.Format("Jan"))
		if w+len(label) > weeks {
			continue
		}
		copy(monthRow[w:], label)
		lastLabelEnd = w + len(label)
	}
	top := "  " + t.faintText(strings.TrimRight(string(monthRow), " "))

	rows := []string{top}
	dayLabels := []string{"Mo", "  ", "We", "  ", "Fr", "  ", "Su"}
	for row := 0; row < 7; row++ {
		var sb strings.Builder
		sb.WriteString(t.faintText(dayLabels[row]) + " ")
		for w := 0; w < weeks; w++ {
			idx := w*7 + (row+1)%7
			if idx >= len(vals) {
				sb.WriteString(" ")
				continue
			}
			lvl := levels(vals[idx])
			d := start.AddDate(0, 0, idx)
			if d.Before(from) || d.After(end) {
				sb.WriteString(t.faintText("·"))
				continue
			}
			if lvl == 0 {
				sb.WriteString(t.faintText("·"))
			} else {
				sb.WriteString(paint("■", heatRamp[lvl]))
			}
		}
		rows = append(rows, sb.String())
	}
	return newBlockFromLines(rows)
}

// legend renders a small "less → more" ramp.
func (t theme) heatLegend() string {
	var sb strings.Builder
	sb.WriteString(t.faintText("less "))
	for _, c := range heatRamp[1:] {
		sb.WriteString(paint("■", c))
	}
	sb.WriteString(t.faintText(" more"))
	return sb.String()
}

// statRow renders a label/value pair padded to width.
func (t theme) statRow(label, value string, width int) string {
	l := t.dimText(label)
	v := paintBold(value, t.Text)
	gap := width - lipgloss.Width(l) - lipgloss.Width(v)
	if gap < 1 {
		gap = 1
	}
	return l + strings.Repeat(" ", gap) + v
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

func fixed(v float64, places int) string {
	return fmt.Sprintf("%.*f", places, v)
}

func hoursLabel(v float64) string {
	if v >= 100 {
		return fmt.Sprintf("%.0fh", v)
	}
	if v >= 10 {
		return fmt.Sprintf("%.1fh", v)
	}
	return fmt.Sprintf("%.2fh", v)
}
