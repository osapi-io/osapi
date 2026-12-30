// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package cli

import (
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/osapi-io/osapi/internal/cli/termtext"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/pattern"
)

// The web UI copies these colors as tokens in ui/src/index.css, and the
// specs' ui.md and cli.md hold the rules for both. Change a color in both.
//
// The logo palette, from asset/logo-dark.svg. The banner is drawn in it and
// headings take their colors from it, so the CLI reads like the README.
var (
	LogoGray    = lipgloss.Color("#8a8a8a")
	LogoCyan    = lipgloss.Color("#00d5ff")
	LogoGreen   = lipgloss.Color("#45ae17")
	LogoYellow  = lipgloss.Color("#ffd100")
	LogoMagenta = lipgloss.Color("#ff00ff")
	LogoBlue    = lipgloss.Color("#2300fd")
	// LogoBlueFaint is the logo's blue at 25% opacity over a dark terminal.
	LogoBlueFaint = lipgloss.Color("#120c4c")
	// LogoBlueText is the logo's blue lifted to read as text on a dark
	// terminal. The logo's own #2300fd is nearly invisible on black.
	LogoBlueText = lipgloss.Color("#6b5cff")
)

// Status colors. They match the web UI, and they mean the same thing in every
// table, so they do not rotate with the headings.
var (
	Green  = lipgloss.Color("#67ea94") // UI --color-status-ready
	Yellow = lipgloss.Color("222")     // warm amber
	Red    = lipgloss.Color("#ef4444") // UI --color-status-error
)

// The styles every renderer in this package uses. Colors are defined in this
// file and nowhere else.
var (
	// HeadingStyle is the base for help section headings and output titles.
	// Each one takes its color from nextHeadingColor.
	HeadingStyle = lipgloss.NewStyle().Bold(true)
	// NameStyle is for what a reader scans for: command and flag names,
	// table column headers and key-value labels.
	NameStyle = lipgloss.NewStyle().Bold(true)
	// ValueStyle is for data. It is the terminal's own color.
	ValueStyle = lipgloss.NewStyle()
	// DimStyle is for secondary text.
	DimStyle = lipgloss.NewStyle().Foreground(LogoGray)
	// OKStyle, WarnStyle and ErrStyle carry a result's status.
	OKStyle = lipgloss.NewStyle().Foreground(Green)
	// URLStyle marks a location a person opens, such as a sub-component's
	// url in the health output. A color, not an underline: lipgloss
	// underlines each character with its own escape sequence.
	URLStyle  = lipgloss.NewStyle().Foreground(LogoCyan)
	WarnStyle = lipgloss.NewStyle().Foreground(Yellow)
	ErrStyle  = lipgloss.NewStyle().Foreground(Red)
)

// The tones of a status word: ok, it needs attention, or it went wrong.
const (
	ToneOK   = "ok"
	ToneWarn = "warn"
	ToneErr  = "err"
)

// StatusTones maps a status word to its tone: green for ok, amber for
// attention, red for wrong. The key is the whole cell or its first word,
// lowercased, so "ok nats://localhost:4222" and "Ready" both match, and a
// verdict of several words has its own tone. A word
// that is not here is plain. A requeue is amber, as pending is: the
// reconcile runs again soon. An ended reconcile is red: it does not run
// again until its key changes, so a person must act on it. A rollout that
// waits, a held host and a stopped rollout ask a person too. The catalog
// endpoint serves this map to the UI, so a page and a terminal show a word
// in the same color.
var StatusTones = map[string]string{
	"ok":              ToneOK,
	"ready":           ToneOK,
	"changed":         ToneOK,
	"completed":       ToneOK,
	"running":         ToneOK,
	"healthy":         ToneOK,
	"active":          ToneOK,
	"enabled":         ToneOK,
	"admitted":        ToneOK,
	"done":            ToneOK,
	"approved":        ToneOK,
	ToneWarn:          ToneWarn,
	"skipped":         ToneWarn,
	"not_found":       ToneWarn,
	"disabled":        ToneWarn,
	"draining":        ToneWarn,
	"drained":         ToneWarn,
	"cordoned":        ToneWarn,
	"paused":          ToneWarn,
	"pending":         ToneWarn,
	"submitted":       ToneWarn,
	"partial":         ToneWarn,
	"partial_failure": ToneWarn,
	"degraded":        ToneWarn,
	"unknown":         ToneWarn,
	"requeue":         ToneWarn,
	"soon":            ToneWarn,
	"waiting":         ToneWarn,
	"held":            ToneWarn,
	"err":             ToneErr,
	"error":           ToneErr,
	"failed":          ToneErr,
	"timeout":         ToneErr,
	"notready":        ToneErr,
	"unhealthy":       ToneErr,
	"rejected":        ToneErr,
	"revoked":         ToneErr,
	"refused":         ToneErr,
	"ended":           ToneErr,
	"expired":         ToneErr,
	"denied":          ToneErr,
	"stopped":         ToneErr,
	// The verdicts of a use of crypto, whole: two start with approved.
	strings.ToLower(cryptoreport.VerdictApproved):    ToneOK,
	strings.ToLower(cryptoreport.VerdictNotOnlyMode): ToneWarn,
	strings.ToLower(cryptoreport.VerdictNotApproved): ToneErr,
}

// A 4xx code leads the status of a trace's HTTP span, as in 404 not found:
// the client asked for something wrong, which needs attention.
func init() {
	for code := 400; code < 500; code++ {
		StatusTones[strconv.Itoa(code)] = ToneWarn
	}
}

// toneStyles is the style of each tone.
var toneStyles = map[string]lipgloss.Style{
	ToneOK:   OKStyle,
	ToneWarn: WarnStyle,
	ToneErr:  ErrStyle,
}

// RenderStatus renders a status word, such as "ok" or "disabled", in its
// status color. A caller that builds a STATUS cell from several styled parts
// renders the status word with this, because the table does not restyle a
// cell that already has styling.
func RenderStatus(
	status string,
) string {
	return statusStyle(status).Render(status)
}

// statusStyle returns the style for a status cell, or ValueStyle when the
// cell does not start with a status word.
func statusStyle(
	cell string,
) lipgloss.Style {
	if tone := ToneOf(cell); tone != "" {
		return toneStyles[tone]
	}

	return ValueStyle
}

// ToneOf is the tone of cell, whole, or of the status word that starts it:
// ToneOK, ToneWarn or ToneErr, or "" when neither has a tone.
func ToneOf(
	cell string,
) string {
	cell = strings.ToLower(strings.TrimSpace(cell))
	if tone, ok := StatusTones[cell]; ok {
		return tone
	}
	word, _, _ := strings.Cut(cell, " ")

	return StatusTones[word]
}

// CountTones maps what a count counts to the tone it takes when above zero.
// A zero is dim whatever it counts: nothing happened. A kind not here is
// plain. The UI reads the same map, from the catalog endpoint.
var CountTones = map[string]string{
	"completed": ToneOK,
	"ok":        ToneOK,
	"changed":   ToneOK,
	"failed":    ToneErr,
	"timeout":   ToneErr,
	"dlq":       ToneErr,
	"errors":    ToneErr,
	"submitted": ToneWarn,
	"pending":   ToneWarn,
	"partial":   ToneWarn,
	"skipped":   ToneWarn,
	"not_found": ToneWarn,
}

// treeLines are the tree lines at the start of cell, such as "│  └─ ", or ""
// for a cell that has none.
func treeLines(
	cell string,
) string {
	if !strings.HasPrefix(cell, "├─ ") && !strings.HasPrefix(cell, "└─ ") &&
		!strings.HasPrefix(cell, "│  ") && !strings.HasPrefix(cell, "   ") {
		return ""
	}

	lines := cell[:len(cell)-len(strings.TrimLeft(cell, "│├└─ "))]
	if !strings.Contains(lines, "─") {
		return ""
	}

	return lines
}

// treeBranches are the prefixes a nested row's first cells start with.
var treeBranches = []string{"├─ ", "└─ ", "│  "}

// renderCell styles one table cell by its column, so every table colors the
// same columns the same way:
//
//   - STATUS takes its status's color.
//   - HOSTNAME is bold, what a reader scans for, like a command name in help.
//     A nested row's tree branch is dimmed and its name left plain.
//   - CONDITIONS is yellow when a condition is set and dim when it is "-".
//   - An ID column is dim: it is for copying, not reading. AGE and CREATED
//     are dim too: when, not what.
//   - TYPE and NAME are bold, what a reader scans for.
//   - METHOD is an HTTP verb, bold. ROUTE and PATH bold their verb and gray
//     their {params}. VERB is bold for a write, which changes the host.
//   - PERMISSION, TIMESTAMP, UPDATED and SINCE are gray, like IDs.
//   - Everything else is in the value style.
func renderCell(
	header string,
	cell string,
) string {
	h := strings.ToUpper(header)
	// The tree lines of a nested row are dim, and the rest of the cell has
	// the style of its column.
	if lines := treeLines(cell); lines != "" && h != "HOSTNAME" && h != "ON" {
		return DimStyle.Render(lines) + renderCell(header, cell[len(lines):])
	}

	switch {
	case h == "STATUS":
		// A cell styled in parts, such as a status, a dim address and a
		// url, keeps its own styling. Styling it again as a whole would end
		// at the first reset inside it.
		if strings.Contains(cell, "\x1b[") {
			return cell
		}

		return statusStyle(cell).Render(cell)
	case h == "HOSTNAME" || h == "ON":
		// A row that continues the one above it, such as a sub-component's
		// url, has only the tree line.
		if cell == "│" {
			return DimStyle.Render(cell)
		}
		for _, b := range treeBranches {
			if rest, ok := strings.CutPrefix(cell, b); ok {
				return DimStyle.Render(b) + ValueStyle.Render(rest)
			}
		}

		return NameStyle.Render(cell)
	case h == "CONDITIONS":
		if strings.TrimSpace(cell) == "" || cell == "-" {
			return DimStyle.Render(cell)
		}

		return WarnStyle.Render(cell)
	case h == "ID" || strings.HasSuffix(h, " ID"), h == "AGE", h == "CREATED",
		h == "TIMESTAMP", h == "UPDATED", h == "SINCE", h == "PERMISSION":
		return DimStyle.Render(cell)
	case h == "TYPE", h == "NAME":
		return NameStyle.Render(cell)
	case h == "METHOD":
		return NameStyle.Render(cell)
	case h == "VERB":
		if strings.EqualFold(strings.TrimSpace(cell), "write") {
			return NameStyle.Render(cell)
		}

		return ValueStyle.Render(cell)
	case h == "ROUTE" || h == "PATH":
		return renderRoute(cell)
	default:
		return ValueStyle.Render(cell)
	}
}

// tints are the dark tints of the heading colors. A block's table headers
// and key-value labels take the tint of its heading's color, so a block reads
// as one unit and labels sit a step below the heading that owns them. The web
// UI does not use them: its labels are gray, so the color of a section does
// not mix with the status colors of the cards under it.
var tints = map[lipgloss.Color]lipgloss.Color{
	LogoCyan:     lipgloss.Color("#0a8fb0"),
	LogoMagenta:  lipgloss.Color("#b030b0"),
	LogoYellow:   lipgloss.Color("#b08f00"),
	LogoGreen:    lipgloss.Color("#3a8f14"),
	LogoBlueText: lipgloss.Color("#5a4cd8"),
}

// currentTint is the tint of the most recent heading's color, or empty
// before any heading.
var currentTint lipgloss.Color

// titleStyle is for a section title in command output. It sets the tint the
// block's labels take.
func titleStyle() lipgloss.Style {
	return headingStyleFor(nextHeadingColor())
}

func headingStyleFor(
	c lipgloss.Color,
) lipgloss.Style {
	currentTint = tints[c]

	return HeadingStyle.Foreground(c)
}

// titleStyleAbove is titleStyle for a title over text in the given status
// styles ("ok", "warn"), never in a color that text is already in.
func titleStyleAbove(
	statuses ...string,
) lipgloss.Style {
	avoid := make([]lipgloss.Color, 0, len(statuses))
	for _, s := range statuses {
		if c, ok := clashes[s]; ok {
			avoid = append(avoid, c)
		}
	}

	return headingStyleFor(nextHeadingColor(avoid...))
}

// headingColors are the logo colors that read as text on a dark terminal.
// Blue is last so it is only reached by a fifth heading. Gray is secondary
// text, and red is never a heading because it means an error.
var headingColors = []lipgloss.Color{
	LogoCyan,
	LogoMagenta,
	LogoYellow,
	LogoGreen,
	LogoBlueText,
}

// headingOrder is headingColors shuffled once per run, so each run looks
// different but no two headings in one output share a color until all five
// are used.
var headingOrder = shuffled(headingColors)

// headingNext is the index of the next heading color in headingOrder.
var headingNext int

func shuffled(
	colors []lipgloss.Color,
) []lipgloss.Color {
	out := append([]lipgloss.Color(nil), colors...)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })

	return out
}

// nextHeadingColor returns the next color for a heading, wrapping after all
// five have been used. A heading is never the color of the text under it, so
// a color in avoid is skipped: the next one that is not is swapped into its
// place, which keeps two headings in one output from sharing a color.
func nextHeadingColor(
	avoid ...lipgloss.Color,
) lipgloss.Color {
	n := len(headingOrder)
	at := headingNext % n
	for k := range n {
		i := (at + k) % n
		if !slices.Contains(avoid, headingOrder[i]) {
			headingOrder[at], headingOrder[i] = headingOrder[i], headingOrder[at]

			break
		}
	}
	headingNext++

	return headingOrder[at]
}

// clashes is the logo color each status style would be mistaken for in a
// heading: yellow above a skip reads as one block, as does green above ok.
var clashes = map[string]lipgloss.Color{
	"warn": LogoYellow,
	"ok":   LogoGreen,
}

// pipe makes the pipe Capture reads through; a test swaps it to fail.
var pipe = os.Pipe

// capturing is set while Capture runs. Then each renderer has color, also one
// that rendererFor binds to a file, because the file is Capture's pipe, which
// is not a terminal.
var capturing bool

// Capture runs fn with stdout redirected and color forced on, and returns what
// it printed with the theme's escape codes intact. The heading colors start
// from the palette's own order rather than the run's shuffle, so the same
// output captures the same way every time. The docs generator uses it to put
// the terminal's exact output on a page.
func Capture(
	fn func(),
) string {
	prevOrder, prevNext := headingOrder, headingNext
	SetHeadingOrder(append([]lipgloss.Color(nil), headingColors...))
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	capturing = true
	defer func() {
		capturing = false
		lipgloss.SetColorProfile(termenv.ColorProfile())
		headingOrder, headingNext = prevOrder, prevNext
	}()

	r, w, err := pipe()
	if err != nil {
		return ""
	}
	orig := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		var buf strings.Builder
		//nolint:errcheck // a short copy shows in the output
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()

	fn()
	FlushKV()

	_ = w.Close()
	os.Stdout = orig

	return <-done
}

// SetHeadingOrder fixes the heading colors and restarts them, for tests.
func SetHeadingOrder(
	colors []lipgloss.Color,
) {
	headingOrder = colors
	headingNext = 0
}

// labelStyle is for table headers and key-value labels.
func labelStyle() lipgloss.Style {
	if currentTint == "" {
		return DimStyle
	}

	return lipgloss.NewStyle().Foreground(currentTint)
}

// rendererFor binds lipgloss to the writer being printed to, so NO_COLOR and
// a non-terminal destination give plain text for that writer rather than for
// stdout.
func rendererFor(
	w io.Writer,
) *lipgloss.Renderer {
	if f, ok := w.(*os.File); ok && !capturing {
		return lipgloss.NewRenderer(f)
	}

	return lipgloss.DefaultRenderer()
}

func render(
	w io.Writer,
	st lipgloss.Style,
	s string,
) string {
	return st.Renderer(rendererFor(w)).Render(s)
}

// colorEnabled reports whether output to w is styled at all.
func colorEnabled(
	w io.Writer,
) bool {
	probe := render(w, lipgloss.NewStyle().Foreground(LogoCyan), "x")

	return strings.ContainsRune(probe, 0x1b)
}

// Mute renders secondary text in the logo's gray.
func Mute(
	w io.Writer,
	s string,
) string {
	return render(w, DimStyle, s)
}

// OK renders s in the success color.
func OK(
	w io.Writer,
	s string,
) string {
	return render(w, OKStyle, s)
}

// Err renders s in the error color.
func Err(
	w io.Writer,
	s string,
) string {
	return render(w, ErrStyle, s)
}

// Success renders msg after a green check, or "[ok]" without color.
func Success(
	w io.Writer,
	msg string,
) string {
	if !colorEnabled(w) {
		return "[ok] " + msg
	}

	return OK(w, "✓") + " " + msg
}

// Failure renders msg after a red cross, or "[err]" without color. A control
// character in msg shows as its escape.
func Failure(
	w io.Writer,
	msg string,
) string {
	msg = termtext.Clean(msg)
	if !colorEnabled(w) {
		return "[err] " + msg
	}

	return Err(w, "✗") + " " + msg
}

// Heading renders a help section heading.
func Heading(
	w io.Writer,
	s string,
) string {
	return render(w, titleStyle(), s)
}

// Sub renders a command or flag name.
func Sub(
	w io.Writer,
	s string,
) string {
	return render(w, NameStyle, s)
}

// flagName matches the flag names at the start of a pflag usage line:
// "  -j, --json" or "      --osapi-file string".
var flagName = pattern.New(`(?m)^(\s+)((?:-\w, )?--[\w-]+)( [a-zA-Z]+)?`)

// Flags bolds the flag names in a pflag usage block and mutes their types.
func Flags(
	w io.Writer,
	usages string,
) string {
	if !colorEnabled(w) {
		return usages
	}

	return flagName.ReplaceAllStringFunc(usages, func(m string) string {
		parts := flagName.FindStringSubmatch(m)

		return parts[1] + Sub(w, parts[2]) + Mute(w, parts[3])
	})
}

// logo is the README logo as a grid of cells, row by row, from
// asset/logo-dark.svg: 17 columns of 16px cells, 4 rows. A dot is empty.
var logo = []string{
	"GGG.NG..GG.GGG.G.",
	"G.G.N..G.G.G.G.G.",
	"C.N..M.BBb.YYY.M.",
	"CCN.YM.B.b.Y...M.",
}

var logoColors = map[byte]lipgloss.Color{
	'G': LogoGray,
	'C': LogoCyan,
	'N': LogoGreen,
	'Y': LogoYellow,
	'M': LogoMagenta,
	'B': LogoBlue,
	'b': LogoBlueFaint,
}

// Banner draws the README logo one grid row per terminal line, each cell two
// columns of full block. A terminal cell is about twice as tall as it is
// wide, so two columns make a square, as in the SVG. Without color it returns
// nothing, because the logo is only shape and color.
func Banner(
	w io.Writer,
) string {
	if !colorEnabled(w) {
		return ""
	}

	var b strings.Builder
	for _, row := range logo {
		b.WriteString("  ")
		for col := 0; col < len(row); col++ {
			c, ok := logoColors[row[col]]
			if !ok {
				b.WriteString("  ")

				continue
			}
			b.WriteString(render(w, lipgloss.NewStyle().Foreground(c), "██"))
		}
		b.WriteString("\n")
	}

	return b.String()
}

// PrintJSON prints a response body as it came from the API, for --json.
func PrintJSON(
	body []byte,
) {
	FlushKV()
	_, _ = fmt.Fprintln(os.Stdout, string(body))
}

// httpVerbs are the methods a ROUTE cell can start with.
var httpVerbs = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true,
}

// renderRoute bolds a route's HTTP verb and grays its {params}, so the shape
// of the path reads before its variables.
func renderRoute(
	cell string,
) string {
	var sb strings.Builder
	rest := cell
	if verb, path, ok := strings.Cut(cell, " "); ok && httpVerbs[verb] {
		sb.WriteString(NameStyle.Render(verb) + " ")
		rest = path
	}
	for len(rest) > 0 {
		i := strings.IndexByte(rest, '{')
		j := strings.IndexByte(rest, '}')
		if i < 0 || j < i {
			sb.WriteString(ValueStyle.Render(rest))

			break
		}
		sb.WriteString(ValueStyle.Render(rest[:i]))
		sb.WriteString(DimStyle.Render(rest[i : j+1]))
		rest = rest[j+1:]
	}

	return sb.String()
}
