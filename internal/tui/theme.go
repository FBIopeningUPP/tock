package tui

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Colors are written as ANSI escapes by tock itself rather than through
// lipgloss's renderer: termenv's profile probe can settle on Ascii inside
// nested ptys (tmux, screen, some terminal wrappers) and then every style is
// silently dropped. Deciding from the environment keeps the UI coloured.

var colorProfile = envProfile()

// envProfile decides colour depth from the environment alone.
func envProfile() termenv.Profile {
	if os.Getenv("NO_COLOR") != "" {
		return termenv.Ascii
	}
	term := os.Getenv("TERM")
	switch {
	case term == "" || term == "dumb":
		return termenv.Ascii
	case os.Getenv("COLORTERM") == "truecolor" || os.Getenv("COLORTERM") == "24bit":
		return termenv.TrueColor
	case strings.Contains(term, "256") || strings.Contains(term, "kitty") ||
		strings.Contains(term, "ghostty") || strings.Contains(term, "alacritty") ||
		strings.Contains(term, "wezterm"):
		return termenv.ANSI256
	default:
		return termenv.ANSI
	}
}

// ansifg builds the escape that starts a foreground colour.
func ansifg(hex string) string {
	r, g, b := hexToRGB(hex)
	switch colorProfile {
	case termenv.Ascii:
		return ""
	case termenv.TrueColor:
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)
	case termenv.ANSI256:
		return fmt.Sprintf("\x1b[38;5;%dm", nearest256(r, g, b))
	default:
		return fmt.Sprintf("%s", ansi16Foreground(r, g, b))
	}
}

func ansibg(hex string) string {
	r, g, b := hexToRGB(hex)
	switch colorProfile {
	case termenv.Ascii:
		return ""
	case termenv.TrueColor:
		return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r, g, b)
	case termenv.ANSI256:
		return fmt.Sprintf("\x1b[48;5;%dm", nearest256(r, g, b))
	default:
		return ansi16Background(r, g, b)
	}
}

const ansiReset = "\x1b[0m"

// paint wraps text in a foreground colour.
// escCache memoises the escape prefix for a colour: painting a frame calls
// this thousands of times with a handful of colours.
var escCache sync.Map

func escFor(hex string) string {
	if v, ok := escCache.Load(hex); ok {
		return v.(string)
	}
	e := ansifg(hex)
	escCache.Store(hex, e)
	return e
}

func paint(text, hex string) string {
	if colorProfile == termenv.Ascii || hex == "" || text == "" {
		return text
	}
	return escFor(hex) + text + ansiReset
}

func paintBold(text, hex string) string {
	if colorProfile == termenv.Ascii {
		return text
	}
	return "\x1b[1m" + ansifg(hex) + text + ansiReset
}

func paintBG(text, fg, bg string) string {
	if colorProfile == termenv.Ascii || text == "" {
		return text
	}
	return ansibg(bg) + ansifg(fg) + text + ansiReset
}

func paintBGBold(text, fg, bg string) string {
	if colorProfile == termenv.Ascii {
		return text
	}
	return "\x1b[1m" + ansibg(bg) + ansifg(fg) + text + ansiReset
}

func nearest256(r, g, b int) int {
	// 16 + 36*r' + 6*g' + b' cube, then the grey ramp; pick the closer one.
	qi := func(v int) int {
		return int(math.Round(float64(v) / 255 * 5))
	}
	qr, qg, qb := qi(r), qi(g), qi(b)
	cube := 16 + 36*qr + 6*qg + qb
	cr := []int{0, 95, 135, 175, 215, 255}[qr]
	cg := []int{0, 95, 135, 175, 215, 255}[qg]
	cb := []int{0, 95, 135, 175, 215, 255}[qb]
	grayAvg := (r + g + b) / 3
	gi := int(math.Round((float64(grayAvg) - 8) / 10))
	if gi < 0 {
		gi = 0
	}
	if gi > 23 {
		gi = 23
	}
	gray := 232 + gi
	gv := 8 + gi*10
	dCube := sq(r-cr) + sq(g-cg) + sq(b-cb)
	dGray := sq(r-gv) + sq(g-gv) + sq(b-gv)
	if dGray < dCube {
		return gray
	}
	return cube
}

func sq(v int) int { return v * v }

func ansi16Foreground(r, g, b int) string {
	return fmt.Sprintf("\x1b[%dm", 30+ansi16Index(r, g, b))
}

func ansi16Background(r, g, b int) string {
	return fmt.Sprintf("\x1b[%dm", 40+ansi16Index(r, g, b))
}

func ansi16Index(r, g, b int) int {
	bright := 0
	if (r+g+b)/3 > 128 {
		bright = 8
	}
	idx := 0
	if r > 96 {
		idx |= 1
	}
	if g > 96 {
		idx |= 2
	}
	if b > 96 {
		idx |= 4
	}
	return idx + bright
}

// theme holds the palette.
type theme struct {
	Accent  string
	Accent2 string
	Accent3 string
	Good    string
	Warn    string
	Bad     string
	Text    string
	Dim     string
	Faint   string
	AI      string
	Human   string
	Border  string
	Surface string
	Ink     string
}

func newTheme() theme {
	return theme{
		Accent:  "#BF5AF2",
		Accent2: "#5AC8FA",
		Accent3: "#FF9F0A",
		Good:    "#32D74B",
		Warn:    "#FFD60A",
		Bad:     "#FF453A",
		Text:    "#E6EDF3",
		Dim:     "#8B949E",
		Faint:   "#4D5560",
		AI:      "#FF6BD6",
		Human:   "#5AC8FA",
		Border:  "#2E3440",
		Surface: "#141821",
		Ink:     "#0B0D12",
	}
}

// t.fg renders text in one colour.
func (t theme) fg(c string) painter { return painter{theme: t, fg: c} }

// theme.bold renders bold text.
func (t theme) bold(c string) painter { return painter{theme: t, fg: c, bold: true} }

// painter is a tiny style builder that writes ANSI directly.
type painter struct {
	theme theme
	fg    string
	bg    string
	bold  bool
}

func (p painter) bgc(c string) painter { p.bg = c; return p }
func (t theme) on(fgColor, bgColor string) painter {
	return painter{theme: t, fg: fgColor, bg: bgColor}
}
func (t theme) onBold(fgColor, bgColor string) painter {
	return painter{theme: t, fg: fgColor, bg: bgColor, bold: true}
}

func (p painter) Render(s string) string {
	if colorProfile == termenv.Ascii || s == "" {
		return s
	}
	var sb strings.Builder
	if p.bold {
		sb.WriteString("\x1b[1m")
	}
	if p.bg != "" {
		sb.WriteString(ansibg(p.bg))
	}
	if p.fg != "" {
		sb.WriteString(ansifg(p.fg))
	}
	sb.WriteString(s)
	sb.WriteString(ansiReset)
	return sb.String()
}

func (t theme) dimText(s string) string   { return paint(s, t.Dim) }
func (t theme) faintText(s string) string { return paint(s, t.Faint) }
func (t theme) label(s string) string {
	return paintBold(strings.ToUpper(s), t.Dim)
}

// keycap renders a keybinding hint.
func (t theme) keycap(key, desc string) string {
	k := paintBG(" "+key+" ", t.Text, "#232833")
	return k + " " + t.dimText(desc)
}

// badge renders an inline pill.
func (t theme) badge(label, color string) string {
	return paintBG(" "+label+" ", color, lerp(color, "#000000", 0.68))
}

func hexToRGB(h string) (int, int, int) {
	h = strings.TrimPrefix(h, "#")
	if len(h) != 6 {
		return 255, 255, 255
	}
	r, _ := strconv.ParseInt(h[0:2], 16, 32)
	g, _ := strconv.ParseInt(h[2:4], 16, 32)
	b, _ := strconv.ParseInt(h[4:6], 16, 32)
	return int(r), int(g), int(b)
}

func rgbToHex(r, g, b int) string {
	return fmt.Sprintf("#%02X%02X%02X", clamp255(r), clamp255(g), clamp255(b))
}

func clamp255(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// lerp blends two hex colours.
func lerp(a, b string, f float64) string {
	ar, ag, ab := hexToRGB(a)
	br, bg, bb := hexToRGB(b)
	f = math.Max(0, math.Min(1, f))
	return rgbToHex(
		int(float64(ar)+(float64(br-ar))*f),
		int(float64(ag)+(float64(bg-ag))*f),
		int(float64(ab)+(float64(bb-ab))*f),
	)
}

// gradient paints a string left-to-right across two colours.
func gradient(s, a, b string) string {
	return gradientStyle(s, a, b, false)
}

func gradientBold(s, a, b string) string {
	return gradientStyle(s, a, b, true)
}

func gradientStyle(s, a, b string, bold bool) string {
	runes := []rune(s)
	if len(runes) == 0 || colorProfile == termenv.Ascii {
		return s
	}
	var out strings.Builder
	for i, r := range runes {
		f := 0.0
		if len(runes) > 1 {
			f = float64(i) / float64(len(runes)-1)
		}
		c := lerp(a, b, f)
		if bold {
			out.WriteString(paintBold(string(r), c))
		} else {
			out.WriteString(paint(string(r), c))
		}
	}
	return out.String()
}

// panel draws a rounded box with a title inlaid in the top border.
func (t theme) panel(title, right string, body block, width int, accent string) block {
	if width < 12 {
		width = 12
	}
	inner := width - 4
	body = body.padRight(inner)

	titleStr := ""
	if title != "" {
		titleStr = " " + paintBold(title, accent) + " "
	}
	rightStr := ""
	if right != "" {
		rightStr = " " + paint(right, t.Dim) + " "
	}
	used := lipgloss.Width(titleStr) + lipgloss.Width(rightStr)
	fill := width - 2 - used - 2
	if fill < 0 {
		fill = 0
	}
	edge := func(s string) string { return paint(s, t.Border) }
	top := edge("╭─") + titleStr + edge(strings.Repeat("─", fill)) + rightStr + edge("─╮")

	lines := []string{top}
	for _, l := range body.lines {
		if w := lipgloss.Width(l); w < inner {
			l += strings.Repeat(" ", inner-w)
		} else if w > inner {
			l = truncateANSI(l, inner)
		}
		lines = append(lines, edge("│")+" "+l+" "+edge("│"))
	}
	lines = append(lines, edge("╰"+strings.Repeat("─", width-2)+"╯"))

	hits := make([]hit, len(body.hits))
	for i, h := range body.hits {
		h.x += 2
		h.y += 1
		hits[i] = h
	}
	return block{lines: lines, w: width, h: len(lines), hits: hits}
}

// fillPanel draws a panel padded to an exact height, so columns line up.
func (t theme) fillPanel(title, right string, body block, width, height int, accent string) block {
	inner := height - 2
	if inner > 0 {
		body = body.padBottomLines(inner)
	}
	return t.panel(title, right, body, width, accent)
}

// plainPanel is a title plus body without a border.
func (t theme) plainPanel(title, right string, body block, width int, accent string) block {
	inner := width
	body = body.padRight(inner)
	head := paintBold(title, accent)
	gap := inner - lipgloss.Width(head) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	lines := []string{head + strings.Repeat(" ", gap) + paint(right, t.Dim)}
	lines = append(lines, body.lines...)
	hits := make([]hit, len(body.hits))
	for i, h := range body.hits {
		h.y += 1
		hits[i] = h
	}
	return block{lines: lines, w: inner, h: len(lines), hits: hits}
}
