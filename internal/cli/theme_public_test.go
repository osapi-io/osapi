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

package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cryptoreport"
)

type ThemePublicTestSuite struct {
	suite.Suite
}

func (suite *ThemePublicTestSuite) TearDownTest() {
	lipgloss.SetColorProfile(termenv.Ascii)
}

// withColor makes the default renderer emit truecolor, as a terminal would.
func withColor() {
	lipgloss.SetColorProfile(termenv.TrueColor)
}

func (suite *ThemePublicTestSuite) TestRoleHelpers() {
	tests := []struct {
		name      string
		color     bool
		render    func(*bytes.Buffer) string
		want      string
		wantColor bool
	}{
		{
			name:   "when plain Mute returns the text",
			render: func(b *bytes.Buffer) string { return cli.Mute(b, "x") },
			want:   "x",
		},
		{
			name:   "when plain OK returns the text",
			render: func(b *bytes.Buffer) string { return cli.OK(b, "x") },
			want:   "x",
		},
		{
			name:   "when plain Err returns the text",
			render: func(b *bytes.Buffer) string { return cli.Err(b, "x") },
			want:   "x",
		},
		{
			name:   "when plain Success marks with ok",
			render: func(b *bytes.Buffer) string { return cli.Success(b, "done") },
			want:   "[ok] done",
		},
		{
			name:   "when plain Failure marks with err",
			render: func(b *bytes.Buffer) string { return cli.Failure(b, "broke") },
			want:   "[err] broke",
		},
		{
			name:   "when a Failure message has a control character it shows as its escape",
			render: func(b *bytes.Buffer) string { return cli.Failure(b, "broke\x1b]52;c;aGk=\a") },
			want:   `[err] broke\x1b]52;c;aGk=\x07`,
		},
		{
			name:      "when colored Success uses a check",
			color:     true,
			render:    func(b *bytes.Buffer) string { return cli.Success(b, "done") },
			want:      "✓",
			wantColor: true,
		},
		{
			name:      "when colored Failure uses a cross",
			color:     true,
			render:    func(b *bytes.Buffer) string { return cli.Failure(b, "broke") },
			want:      "✗",
			wantColor: true,
		},
		{
			name:      "when colored Sub is bold",
			color:     true,
			render:    func(b *bytes.Buffer) string { return cli.Sub(b, "agent") },
			want:      "agent",
			wantColor: true,
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			lipgloss.SetColorProfile(termenv.Ascii)
			if tc.color {
				withColor()
			}

			got := tc.render(&bytes.Buffer{})

			assert.Contains(suite.T(), got, tc.want)
			assert.Equal(suite.T(), tc.wantColor, strings.ContainsRune(got, 0x1b))
		})
	}
}

func (suite *ThemePublicTestSuite) TestFileWriter() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the writer is a file and not a terminal, it renders plain",
			validateFunc: func() {
				// A file that is not a terminal renders plain.
				f, err := os.CreateTemp(suite.T().TempDir(), "out")
				suite.Require().NoError(err)
				defer func() { _ = f.Close() }()

				assert.Equal(suite.T(), "x", cli.Mute(f, "x"))
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, tc.validateFunc)
	}
}

func (suite *ThemePublicTestSuite) TestHeading() {
	tests := []struct {
		name  string
		order []lipgloss.Color
		count int
		want  []string
	}{
		{
			name:  "when headings are rendered each takes the next color",
			order: []lipgloss.Color{cli.LogoCyan, cli.LogoMagenta},
			count: 2,
			want:  []string{"0;213;255", "255;0;255"},
		},
		{
			name:  "when more headings than colors the order wraps",
			order: []lipgloss.Color{cli.LogoCyan, cli.LogoMagenta},
			count: 3,
			want:  []string{"0;213;255", "255;0;255", "0;213;255"},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			withColor()
			cli.SetHeadingOrder(tc.order)

			for i := 0; i < tc.count; i++ {
				got := cli.Heading(&bytes.Buffer{}, "Usage:")
				assert.Contains(suite.T(), got, tc.want[i])
				assert.Contains(suite.T(), got, "Usage:")
			}
		})
	}
}

func (suite *ThemePublicTestSuite) TestFlags() {
	usages := "  -j, --json                Enable JSON output\n" +
		"  -f, --osapi-file string   Path to config file"

	tests := []struct {
		name         string
		color        bool
		validateFunc func(string)
	}{
		{
			name: "when plain returns the usages unchanged",
			validateFunc: func(got string) {
				assert.Equal(suite.T(), usages, got)
			},
		},
		{
			name:  "when colored styles names and keeps descriptions",
			color: true,
			validateFunc: func(got string) {
				assert.Contains(suite.T(), got, "--json")
				assert.Contains(suite.T(), got, "--osapi-file")
				assert.Contains(suite.T(), got, "Path to config file")
				assert.Contains(suite.T(), got, "\x1b[")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			lipgloss.SetColorProfile(termenv.Ascii)
			if tc.color {
				withColor()
			}

			tc.validateFunc(cli.Flags(&bytes.Buffer{}, usages))
		})
	}
}

func (suite *ThemePublicTestSuite) TestBanner() {
	tests := []struct {
		name         string
		color        bool
		validateFunc func(string)
	}{
		{
			name: "when plain draws nothing",
			validateFunc: func(got string) {
				assert.Empty(suite.T(), got)
			},
		},
		{
			name:  "when colored draws the four rows of the logo",
			color: true,
			validateFunc: func(got string) {
				lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
				assert.Len(suite.T(), lines, 4)
				assert.Contains(suite.T(), got, "██")
				// Every color of the logo appears.
				for _, rgb := range []string{
					"138;138;138", "0;213;255", "69;174;23",
					"255;209;0", "255;0;255", "35;0;253", "18;12;76",
				} {
					assert.Contains(suite.T(), got, rgb)
				}
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			lipgloss.SetColorProfile(termenv.Ascii)
			if tc.color {
				withColor()
			}

			tc.validateFunc(cli.Banner(&bytes.Buffer{}))
		})
	}
}

func (suite *ThemePublicTestSuite) TestRenderCell() {
	tests := []struct {
		name   string
		header string
		cell   string
		want   string
	}{
		{name: "when a status", header: "STATUS", cell: "ok", want: "ok"},
		{name: "when a hostname", header: "HOSTNAME", cell: "web-01", want: "web-01"},
		{name: "when a nested hostname", header: "HOSTNAME", cell: "├─ facts", want: "facts"},
		{name: "when no condition", header: "CONDITIONS", cell: "-", want: "-"},
		{
			name:   "when a condition is set",
			header: "CONDITIONS",
			cell:   "DiskPressure",
			want:   "DiskPressure",
		},
		{name: "when an ID", header: "JOB ID", cell: "abc", want: "abc"},
		{name: "when a name", header: "NAME", cell: "sysctl", want: "sysctl"},
		{name: "when an HTTP method", header: "METHOD", cell: "GET", want: "GET"},
		{name: "when a write", header: "VERB", cell: "write", want: "write"},
		{name: "when a read", header: "VERB", cell: "read", want: "read"},
		{name: "when a route", header: "ROUTE", cell: "GET /api/{hostname}/x", want: "/x"},
		{
			name:   "when a route with an open brace",
			header: "ROUTE",
			cell:   "/api/{broken",
			want:   "/api/{broken",
		},
		{name: "when any other column", header: "VALUE", cell: "10", want: "10"},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Contains(cli.ExportRenderCell(tc.header, tc.cell), tc.want)
		})
	}
}

func (suite *ThemePublicTestSuite) TestCapture() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when no pipe can be made, nothing is captured",
			validateFunc: func() {
				cli.SetPipe(
					func() (*os.File, *os.File, error) { return nil, nil, errors.New("no pipe") },
				)
				defer cli.ResetPipe()

				suite.Empty(cli.Capture(func() {}))
			},
		},
		{
			name: "when a status line prints to stdout, the capture has its color",
			validateFunc: func() {
				out := cli.Capture(func() {
					fmt.Fprintln(os.Stdout, cli.Success(os.Stdout, "web-01 deleted"))
				})

				suite.Contains(
					out,
					"\x1b[",
				)
				suite.Contains(out, "✓\x1b[0m web-01 deleted")
				suite.NotContains(out, "[ok]")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, tc.validateFunc)
	}
}

func (suite *ThemePublicTestSuite) TestStatus() {
	const url = "http://hub.example.ts.net:8080/"

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a status cell already has styling keeps it",
			validateFunc: func() {
				withColor()
				cell := cli.RenderStatus("ok") + " " +
					cli.DimStyle.Render("http://0.0.0.0:8080") + " " +
					cli.URLStyle.Render(url)

				suite.Equal(cell, cli.ExportRenderCell("STATUS", cell))
			},
		},
		{
			name: "when a hostname cell is only a tree line renders it dim",
			validateFunc: func() {
				withColor()

				suite.Equal(cli.DimStyle.Render("│"), cli.ExportRenderCell("HOSTNAME", "│"))
			},
		},
		{
			name: "when a status cell is plain colors it by its status word",
			validateFunc: func() {
				withColor()

				suite.Equal(
					cli.OKStyle.Render("ok"),
					cli.ExportRenderCell("STATUS", "ok"),
				)
				suite.Equal(cli.OKStyle.Render("ok"), cli.RenderStatus("ok"))
				suite.Equal(cli.ValueStyle.Render("web-01"), cli.RenderStatus("web-01"))
			},
		},
		{
			name: "when a reconcile outcome is a status word colors it by its tone",
			validateFunc: func() {
				withColor()

				suite.Equal(cli.OKStyle.Render("done"), cli.RenderStatus("done"))
				suite.Equal(cli.ErrStyle.Render("error"), cli.RenderStatus("error"))
				suite.Equal(cli.ErrStyle.Render("ended"), cli.RenderStatus("ended"))
				suite.Equal(cli.WarnStyle.Render("requeue"), cli.RenderStatus("requeue"))
				suite.Equal(cli.WarnStyle.Render("paused"), cli.RenderStatus("paused"))
			},
		},
		{
			name: "when a span status leads with a 4xx code colors it as a warning",
			validateFunc: func() {
				withColor()

				suite.Equal(
					cli.WarnStyle.Render("404 not found"),
					cli.ExportRenderCell("STATUS", "404 not found"),
				)
				suite.Equal(cli.ValueStyle.Render("200"), cli.RenderStatus("200"))
			},
		},
		{
			name: "when a styled cell fits by visible width the table does not cut it",
			validateFunc: func() {
				withColor()
				// 66 visible characters, under the 79 cap; with its escape
				// sequences it is longer than 79 bytes.
				cell := cli.RenderStatus("ok") + " " +
					cli.DimStyle.Render("http://0.0.0.0:8080") + " " +
					cli.URLStyle.Render("http://johns-hub.example.ts.net:8080/")
				suite.Greater(len(cell), 79)

				out := captureStdout(func() {
					cli.PrintCompactTable([]cli.Section{{
						Headers: []string{"NAME", "STATUS"},
						Rows:    [][]string{{"api", cell}},
					}})
				})

				suite.Contains(out, "johns-hub.example.ts.net:8080/")
				suite.NotContains(out, "…")
			},
		},
		{
			name: "when a styled cell is wider than the cap cuts it by visible width",
			validateFunc: func() {
				withColor()
				long := "http://" + strings.Repeat("a", 90) + ".example/"
				cell := cli.RenderStatus("ok") + " " + cli.URLStyle.Render(long)

				out := captureStdout(func() {
					cli.PrintCompactTable([]cli.Section{{
						Headers: []string{"NAME", "STATUS"},
						Rows:    [][]string{{"api", cell}},
					}})
				})

				suite.Contains(out, "…")
				for _, line := range strings.Split(out, "\n") {
					// The indent, NAME and its gap, then the capped column.
					suite.LessOrEqual(lipgloss.Width(line), 2+len("NAME")+2+79)
				}
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

func (suite *ThemePublicTestSuite) TestToneOf() {
	tests := []struct {
		name string
		cell string
		want string
	}{
		{name: "an ok word", cell: "Ready", want: cli.ToneOK},
		{name: "a word that needs attention", cell: "Draining", want: cli.ToneWarn},
		{name: "the warn tone is its own word", cell: "warn", want: cli.ToneWarn},
		{name: "a wrong word, the first of the cell", cell: "error nats down", want: cli.ToneErr},
		{name: "a word with no tone", cell: "removed", want: ""},
		{name: "a requeue runs again soon", cell: "requeue", want: cli.ToneWarn},
		{name: "a certificate that expires soon", cell: "soon", want: cli.ToneWarn},
		{name: "a certificate that expired", cell: "expired", want: cli.ToneErr},
		{
			name: "a verdict whole, not by its first word",
			cell: cryptoreport.VerdictNotOnlyMode,
			want: cli.ToneWarn,
		},
		{name: "an approved verdict", cell: cryptoreport.VerdictApproved, want: cli.ToneOK},
		{name: "a verdict not approved", cell: cryptoreport.VerdictNotApproved, want: cli.ToneErr},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, cli.ToneOf(tc.cell))
		})
	}
}

func (suite *ThemePublicTestSuite) TestPrintJSON() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it prints the JSON and a new line",
			validateFunc: func() {
				assert.Equal(
					suite.T(),
					"{\"a\":1}\n",
					captureStdout(func() { cli.PrintJSON([]byte(`{"a":1}`)) }),
				)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, tc.validateFunc)
	}
}

// TestTreeCell holds the rows of a tree in a table: the tree lines keep
// their spacing, and they are dim in any column.
func (suite *ThemePublicTestSuite) TestTreeCell() {
	tests := []struct {
		name   string
		column string
		cell   string
	}{
		{
			name:   "when a cell has no tree lines, it is the cell",
			column: "SPAN",
			cell:   "job.publish",
		},
		{
			name:   "when a cell has tree lines, they keep their spacing",
			column: "SPAN",
			cell:   "│  └─ job.process",
		},
		{
			name:   "when a cell of a different column has tree lines, they stay",
			column: "TYPE",
			cell:   "└─ api",
		},
		{name: "when a cell starts with spaces, they stay", column: "TYPE", cell: "   x"},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Equal(tc.cell, ansi(cli.ExportRenderCell(tc.column, tc.cell)))
		})
	}
}

func (suite *ThemePublicTestSuite) TestTreeSpacingIsKept() {
	out := cli.Capture(func() {
		cli.PrintCompactTable([]cli.Section{{
			Title:     "Spans",
			Headers:   []string{"TYPE", "DETAIL"},
			Rows:      [][]string{{"│     └─ file.write", "a  b"}, {"two\nlines", "x"}},
			Reference: true,
		}})
	})

	plain := ansi(out)
	suite.Contains(plain, "│     └─ file.write")
	suite.Contains(plain, "a b")
	suite.Contains(plain, "two lines")
}

// ansi drops the color codes of s.
func ansi(
	s string,
) string {
	var b strings.Builder
	skip := false
	for _, r := range s {
		switch {
		case r == '\x1b':
			skip = true
		case skip && r == 'm':
			skip = false
		case !skip:
			b.WriteRune(r)
		}
	}

	return b.String()
}

func TestThemePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ThemePublicTestSuite))
}
