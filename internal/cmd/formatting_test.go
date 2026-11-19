package cmd_test

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rivo/uniseg"

	"github.com/pipik-roman/rowlite/internal/cmd"
)

// TestListCmd_PrettyWideTable_FormattingBounds verifies that
// rendering a wide narrative table with --format pretty enforces terminal
// viewport bounds (max line length <= 100 characters).
func TestListCmd_PrettyWideTable_FormattingBounds(t *testing.T) {
	dbPath := filepath.Join("testdata", "wide_ideas.table.md")

	listCmd := silenceCmd(cmd.NewListCmd())
	var prettyBuf bytes.Buffer
	listCmd.SetOut(&prettyBuf)
	listCmd.SetArgs([]string{dbPath, "--format", "pretty", "--max-width", "100"})

	if err := listCmd.Execute(); err != nil {
		t.Fatalf("pretty format execution failed: %v", err)
	}

	output := prettyBuf.String()
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 0 {
		t.Fatalf("expected non-empty pretty table output, got empty")
	}

	const expectedWidth = 100
	for idx, line := range lines {
		cleanLine := strings.TrimRight(line, "\r")
		lineWidth := uniseg.StringWidth(cleanLine)
		if lineWidth > expectedWidth {
			t.Errorf("line %d exceeds maximum width %d: got %d columns\nLine: %s",
				idx, expectedWidth, lineWidth, cleanLine)
		}
	}
}

// TestListCmd_StaggeredFolding_ZeroTruncation verifies that narrative columns
// are soft-wrapped without truncating any words or sentences.
func TestListCmd_StaggeredFolding_ZeroTruncation(t *testing.T) {
	dbPath := filepath.Join("testdata", "wide_ideas.table.md")

	listCmd := silenceCmd(cmd.NewListCmd())
	var prettyBuf bytes.Buffer
	listCmd.SetOut(&prettyBuf)
	listCmd.SetArgs([]string{dbPath, "--format", "pretty", "--max-width", "100"})

	if err := listCmd.Execute(); err != nil {
		t.Fatalf("pretty format execution failed: %v", err)
	}

	output := prettyBuf.String()

	// Verify all key narrative words from Row 1 are intact
	expectedWords := []string{
		"High-throughput", "asynchronous", "message", "broker", "zero-copy",
		"memory", "ring", "buffers", "scatter-gather", "saturation",
	}
	for _, word := range expectedWords {
		if !strings.Contains(output, word) {
			t.Errorf("expected output to contain word %q (zero truncation), but was missing", word)
		}
	}

	// Verify column headers exist in the single top header block
	if !strings.Contains(output, "Id") || !strings.Contains(output, "Tags") || !strings.Contains(output, "Idea") {
		t.Errorf("expected top header line 1 with Id, Tags, Idea")
	}
	if !strings.Contains(output, "Resources") || !strings.Contains(output, "created_at") || !strings.Contains(output, "updated_at") {
		t.Errorf("expected top header line 2 with Resources, created_at, updated_at")
	}
}

// TestListCmd_NoWrap_Flag verifies that --nowrap preserves the unconstrained 1-line-per-record grid.
func TestListCmd_NoWrap_Flag(t *testing.T) {
	dbPath := filepath.Join("testdata", "wide_ideas.table.md")

	listCmd := silenceCmd(cmd.NewListCmd())
	var buf bytes.Buffer
	listCmd.SetOut(&buf)
	listCmd.SetArgs([]string{dbPath, "--format", "pretty", "--nowrap", "--head", "1"})

	if err := listCmd.Execute(); err != nil {
		t.Fatalf("pretty nowrap failed: %v", err)
	}

	output := buf.String()
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 0 {
		t.Fatalf("expected non-empty output")
	}

	// In nowrap mode, line 0 top border and data lines exceed 200 characters
	firstLine := strings.TrimRight(lines[0], "\r")
	if uniseg.StringWidth(firstLine) < 200 {
		t.Errorf("expected nowrap line to be wide (>200 columns), got %d columns", uniseg.StringWidth(firstLine))
	}
}

// TestListCmd_ExpandedCardView verifies that -x / --expanded outputs clean vertical key-value cards.
func TestListCmd_ExpandedCardView(t *testing.T) {
	dbPath := filepath.Join("testdata", "wide_ideas.table.md")

	listCmd := silenceCmd(cmd.NewListCmd())
	var buf bytes.Buffer
	listCmd.SetOut(&buf)
	listCmd.SetArgs([]string{dbPath, "-x", "--head", "2", "--max-width", "90"})

	if err := listCmd.Execute(); err != nil {
		t.Fatalf("expanded format failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "-[ RECORD 1 ]") || !strings.Contains(output, "-[ RECORD 2 ]") {
		t.Errorf("expected output to contain -[ RECORD 1 ] and -[ RECORD 2 ], got:\n%s", output)
	}
	if !strings.Contains(output, "Id         :") || !strings.Contains(output, "Idea       :") {
		t.Errorf("expected key-value label formatting, got:\n%s", output)
	}
}

func displayPositionsOfPipe(line string) []int {
	var positions []int
	col := 0
	g := uniseg.NewGraphemes(line)
	for g.Next() {
		if g.Str() == "│" {
			positions = append(positions, col)
		}
		col += g.Width()
	}
	return positions
}

// TestListCmd_UnicodeDisplayWidthAlignment verifies that staggered pretty rendering
// aligns right borders and internal column separators by terminal display width
// when rows contain CJK characters, emojis, and variation-selector sequences.
func TestListCmd_UnicodeDisplayWidthAlignment(t *testing.T) {
	dbPath := filepath.Join("..", "core", "testdata", "large_table_10k.md")

	for _, maxWidth := range []int{100, 140} {
		listCmd := silenceCmd(cmd.NewListCmd())
		var buf bytes.Buffer
		listCmd.SetOut(&buf)
		listCmd.SetArgs([]string{dbPath, "--head", "10", "--format", "pretty", "--max-width", stringFromInt(maxWidth)})

		if err := listCmd.Execute(); err != nil {
			t.Fatalf("pretty format (max-width %d) failed: %v", maxWidth, err)
		}

		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		if len(lines) == 0 {
			t.Fatalf("expected non-empty output for max-width %d", maxWidth)
		}

		expectedWidth := uniseg.StringWidth(strings.TrimRight(lines[0], "\r"))
		if expectedWidth > maxWidth {
			t.Fatalf("top border width %d exceeds max-width %d", expectedWidth, maxWidth)
		}

		// Map leading box prefix ("│", "││", ...) from header rows to expected divider columns.
		headerDividers := make(map[int][]int)
		for _, rawLine := range lines {
			line := strings.TrimRight(rawLine, "\r")
			if strings.HasPrefix(line, "╞") {
				break
			}
			if strings.HasPrefix(line, "│") && !strings.Contains(line, "┌") {
				depth := countLeadingPipes(line)
				headerDividers[depth] = displayPositionsOfPipe(line)
			}
		}

		for idx, rawLine := range lines {
			line := strings.TrimRight(rawLine, "\r")
			w := uniseg.StringWidth(line)
			if w != expectedWidth {
				t.Errorf("max-width %d line %d display width mismatch: got %d, want %d\nLine: %s",
					maxWidth, idx, w, expectedWidth, line)
			}
			if strings.Contains(line, "🚀") || strings.Contains(line, "⚠️") || strings.Contains(line, "日本語") {
				depth := countLeadingPipes(line)
				wantCols := headerDividers[depth]
				rowDividerCols := displayPositionsOfPipe(line)
				if len(rowDividerCols) != len(wantCols) {
					t.Errorf("max-width %d line %d divider count mismatch: got %v, want %v\nLine: %s",
						maxWidth, idx, rowDividerCols, wantCols, line)
					continue
				}
				for i := range wantCols {
					if rowDividerCols[i] != wantCols[i] {
						t.Errorf("max-width %d line %d divider %d misaligned: got col %d, want col %d\nLine: %s",
							maxWidth, idx, i, rowDividerCols[i], wantCols[i], line)
					}
				}
			}
		}
	}
}

func countLeadingPipes(line string) int {
	count := 0
	for _, r := range line {
		if r == '│' {
			count++
		} else {
			break
		}
	}
	return count
}

// TestListCmd_PrettyNoWrap_UnicodeAlignment verifies --format pretty --nowrap
// maintains uniform display width across CJK and emoji rows.
func TestListCmd_PrettyNoWrap_UnicodeAlignment(t *testing.T) {
	dbPath := filepath.Join("..", "core", "testdata", "large_table_10k.md")

	listCmd := silenceCmd(cmd.NewListCmd())
	var buf bytes.Buffer
	listCmd.SetOut(&buf)
	listCmd.SetArgs([]string{dbPath, "--head", "10", "--format", "pretty", "--nowrap"})

	if err := listCmd.Execute(); err != nil {
		t.Fatalf("pretty nowrap failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) < 5 {
		t.Fatalf("expected at least 5 lines, got %d", len(lines))
	}

	expectedWidth := uniseg.StringWidth(strings.TrimRight(lines[0], "\r"))
	headerDividers := displayPositionsOfPipe(strings.TrimRight(lines[1], "\r"))
	for idx, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		if w := uniseg.StringWidth(line); w != expectedWidth {
			t.Errorf("nowrap line %d width mismatch: got %d, want %d\nLine: %s", idx, w, expectedWidth, line)
		}
		if strings.HasPrefix(line, "│") {
			rowDividers := displayPositionsOfPipe(line)
			if len(rowDividers) != len(headerDividers) {
				t.Errorf("nowrap line %d divider count mismatch: got %v, want %v", idx, rowDividers, headerDividers)
				continue
			}
			for i := range headerDividers {
				if rowDividers[i] != headerDividers[i] {
					t.Errorf("nowrap line %d divider %d misaligned: got %d, want %d\nLine: %s",
						idx, i, rowDividers[i], headerDividers[i], line)
				}
			}
		}
	}
}

// TestWrapSoft_UnicodeGraphemes verifies WrapSoft wraps by display width without
// splitting multi-rune grapheme clusters (such as variation selectors or ZWJ emoji).
func TestWrapSoft_UnicodeGraphemes(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		width int
		want  []string
	}{
		{
			name:  "CJK word split",
			text:  "日本語テスト",
			width: 5,
			want:  []string{"日本", "語テ", "スト"},
		},
		{
			name:  "Emoji variation selector intact",
			text:  "⚠️⚠️⚠️",
			width: 4,
			want:  []string{"⚠️⚠️", "⚠️"},
		},
		{
			name:  "Long wide word after short word",
			text:  "hi 日本語テスト",
			width: 5,
			want:  []string{"hi", "日本", "語テ", "スト"},
		},
		{
			name:  "ZWJ family emoji intact",
			text:  "👨‍👩‍👧abc",
			width: 3,
			want:  []string{"👨‍👩‍👧a", "bc"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := cmd.WrapSoft(tc.text, tc.width)
			if len(got) != len(tc.want) {
				t.Fatalf("WrapSoft(%q, %d) = %q, want %q", tc.text, tc.width, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("line %d = %q, want %q", i, got[i], tc.want[i])
				}
				if w := uniseg.StringWidth(got[i]); w > tc.width {
					t.Errorf("line %d %q exceeds width %d (got %d)", i, got[i], tc.width, w)
				}
			}
		})
	}
}

// TestListCmd_ExpandedCardView_Unicode verifies -x aligns wide headers and values.
func TestListCmd_ExpandedCardView_Unicode(t *testing.T) {
	dbPath := filepath.Join("..", "core", "testdata", "large_table_10k.md")

	listCmd := silenceCmd(cmd.NewListCmd())
	var buf bytes.Buffer
	listCmd.SetOut(&buf)
	listCmd.SetArgs([]string{dbPath, "--head", "10", "-x", "--max-width", "60"})

	if err := listCmd.Execute(); err != nil {
		t.Fatalf("expanded unicode list failed: %v", err)
	}

	for idx, rawLine := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if w := uniseg.StringWidth(line); w > 60 {
			t.Errorf("expanded line %d exceeds max-width 60: got %d\nLine: %s", idx, w, line)
		}
	}
}

func stringFromInt(n int) string {
	return strconv.Itoa(n)
}
