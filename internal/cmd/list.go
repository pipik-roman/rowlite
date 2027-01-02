package cmd

import (
	"bufio"
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/pipik-roman/rowlite/internal/core"
)

// TableRenderer defines the interface for formatting and printing table outputs.
type TableRenderer interface {
	Render(out io.Writer, headers []string, rows [][]string) error
}

const gfmStreamBufferSize = 64 * 1024

// GFMRenderer formats and writes the table in Github Flavored Markdown.
type GFMRenderer struct {
	Alignments []string
}

func (g GFMRenderer) Render(out io.Writer, headers []string, rows [][]string) error {
	bw := bufio.NewWriterSize(out, gfmStreamBufferSize)
	if err := core.WriteGFMLine(bw, headers); err != nil {
		return err
	}
	if err := bw.WriteByte('\n'); err != nil {
		return err
	}
	seps := make([]string, len(headers))
	for i := range seps {
		if i < len(g.Alignments) && strings.TrimSpace(g.Alignments[i]) != "" {
			seps[i] = g.Alignments[i]
		} else {
			seps[i] = "---"
		}
	}
	if err := core.WriteGFMLine(bw, seps); err != nil {
		return err
	}
	if err := bw.WriteByte('\n'); err != nil {
		return err
	}
	for _, row := range rows {
		if err := core.WriteGFMLine(bw, row); err != nil {
			return err
		}
		if err := bw.WriteByte('\n'); err != nil {
			return err
		}
	}
	return bw.Flush()
}

// PrettyRenderer formats and writes the table as an easy-to-read, Unicode-boxed aligned table.
type PrettyRenderer struct {
	Alignments []string
}

func displayWidth(s string) int {
	return uniseg.StringWidth(s)
}

func formatAlignedCell(val string, colWidth int, alignStr string) string {
	valLen := displayWidth(val)
	pad := colWidth - valLen
	if pad <= 0 {
		return val
	}

	alignStr = strings.TrimSpace(alignStr)
	hasLeft := strings.HasPrefix(alignStr, ":")
	hasRight := strings.HasSuffix(alignStr, ":")

	if hasLeft && hasRight {
		// Center alignment
		leftPad := pad / 2
		rightPad := pad - leftPad
		return strings.Repeat(" ", leftPad) + val + strings.Repeat(" ", rightPad)
	} else if hasRight {
		// Right alignment
		return strings.Repeat(" ", pad) + val
	}
	// Left alignment (default)
	return val + strings.Repeat(" ", pad)
}

func (p PrettyRenderer) Render(out io.Writer, headers []string, rows [][]string) error {
	if len(headers) == 0 {
		return nil
	}

	// Calculate maximum display width of each column
	colWidths := make([]int, len(headers))
	for i, h := range headers {
		colWidths[i] = displayWidth(h)
	}

	for _, row := range rows {
		for i, val := range row {
			if i < len(colWidths) {
				w := displayWidth(val)
				if w > colWidths[i] {
					colWidths[i] = w
				}
			}
		}
	}

	var sb strings.Builder

	// Top border: ┌─────┬──────────┐
	sb.WriteString("┌")
	for i, w := range colWidths {
		if i > 0 {
			sb.WriteString("┬")
		}
		sb.WriteString(strings.Repeat("─", w+2))
	}
	sb.WriteString("┐\n")

	// Header row: │ col1 │ col2     │
	sb.WriteString("│")
	for i, h := range headers {
		align := ""
		if i < len(p.Alignments) {
			align = p.Alignments[i]
		}
		sb.WriteString(" ")
		sb.WriteString(formatAlignedCell(h, colWidths[i], align))
		sb.WriteString(" │")
	}
	sb.WriteString("\n")

	// Separator line: ├─────┼──────────┤
	sb.WriteString("├")
	for i, w := range colWidths {
		if i > 0 {
			sb.WriteString("┼")
		}
		sb.WriteString(strings.Repeat("─", w+2))
	}
	sb.WriteString("┤\n")

	// Data rows: │ val1 │ val2     │
	for _, row := range rows {
		sb.WriteString("│")
		for i, w := range colWidths {
			val := ""
			if i < len(row) {
				val = row[i]
			}
			align := ""
			if i < len(p.Alignments) {
				align = p.Alignments[i]
			}
			sb.WriteString(" ")
			sb.WriteString(formatAlignedCell(val, w, align))
			sb.WriteString(" │")
		}
		sb.WriteString("\n")
	}

	// Bottom border: └─────┴──────────┘
	sb.WriteString("└")
	for i, w := range colWidths {
		if i > 0 {
			sb.WriteString("┴")
		}
		sb.WriteString(strings.Repeat("─", w+2))
	}
	sb.WriteString("┘\n")

	_, err := io.WriteString(out, sb.String())
	return err
}

const (
	jsonStreamBufferSize = 64 * 1024
	jsonHexDigits        = "0123456789abcdef"
)

type jsonColumn struct {
	key        string
	encodedKey string
	colIdx     int
	isRowIndex bool
}

// buildJSONColumnPlan deduplicates headers with last-column-wins semantics,
// optionally inserts "__row_index__" (overwritten if a header has the same name),
// sorts columns once by key name, and pre-encodes each key as `"<escaped>": `.
func buildJSONColumnPlan(headers []string, includeRowIndex bool) []jsonColumn {
	capHint := len(headers)
	if includeRowIndex {
		capHint++
	}
	cols := make([]jsonColumn, 0, capHint)

	if includeRowIndex {
		cols = append(cols, jsonColumn{
			key:        "__row_index__",
			colIdx:     -1,
			isRowIndex: true,
		})
	}

	if capHint <= 32 {
		for colIdx, h := range headers {
			found := false
			for i := range cols {
				if cols[i].key == h {
					cols[i].colIdx = colIdx
					cols[i].isRowIndex = false
					found = true
					break
				}
			}
			if !found {
				cols = append(cols, jsonColumn{
					key:    h,
					colIdx: colIdx,
				})
			}
		}
	} else {
		seen := make(map[string]int, capHint)
		if includeRowIndex {
			seen["__row_index__"] = 0
		}
		for colIdx, h := range headers {
			if idx, ok := seen[h]; ok {
				cols[idx].colIdx = colIdx
				cols[idx].isRowIndex = false
			} else {
				seen[h] = len(cols)
				cols = append(cols, jsonColumn{
					key:    h,
					colIdx: colIdx,
				})
			}
		}
	}

	slices.SortFunc(cols, func(a, b jsonColumn) int {
		return cmp.Compare(a.key, b.key)
	})

	// Pre-encode all keys into a single contiguous buffer to minimize allocations.
	totalLen := 0
	for i := range cols {
		totalLen += len(cols[i].key) + 4 // `"key": `
	}
	buf := make([]byte, 0, totalLen)
	offsets := make([][2]int, len(cols))
	for i := range cols {
		start := len(buf)
		buf = appendJSONString(buf, cols[i].key)
		buf = append(buf, ':', ' ')
		offsets[i] = [2]int{start, len(buf)}
	}
	encodedAll := string(buf)
	for i := range cols {
		cols[i].encodedKey = encodedAll[offsets[i][0]:offsets[i][1]]
	}

	return cols
}

// appendJSONString appends s as a JSON string literal matching encoding/json with SetEscapeHTML(false).
func appendJSONString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b >= 0x20 && b != '\\' && b != '"' {
				i++
				continue
			}
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			switch b {
			case '\\', '"':
				dst = append(dst, '\\', b)
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', jsonHexDigits[b>>4], jsonHexDigits[b&0xF])
			}
			i++
			start = i
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && size == 1 {
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			dst = append(dst, `\ufffd`...)
			i += size
			start = i
			continue
		}
		if c == '\u2028' || c == '\u2029' {
			if start < i {
				dst = append(dst, s[start:i]...)
			}
			dst = append(dst, '\\', 'u', '2', '0', '2', jsonHexDigits[c&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		dst = append(dst, s[start:]...)
	}
	return append(dst, '"')
}

// writeJSONString writes s as a JSON string literal directly to bw,
// matching encoding/json with SetEscapeHTML(false) without heap allocations.
func writeJSONString(bw *bufio.Writer, s string) error {
	if err := bw.WriteByte('"'); err != nil {
		return err
	}
	start := 0
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b >= 0x20 && b != '\\' && b != '"' {
				i++
				continue
			}
			if start < i {
				if _, err := bw.WriteString(s[start:i]); err != nil {
					return err
				}
			}
			var err error
			switch b {
			case '\\':
				_, err = bw.WriteString(`\\`)
			case '"':
				_, err = bw.WriteString(`\"`)
			case '\b':
				_, err = bw.WriteString(`\b`)
			case '\f':
				_, err = bw.WriteString(`\f`)
			case '\n':
				_, err = bw.WriteString(`\n`)
			case '\r':
				_, err = bw.WriteString(`\r`)
			case '\t':
				_, err = bw.WriteString(`\t`)
			default:
				var esc [6]byte
				esc[0] = '\\'
				esc[1] = 'u'
				esc[2] = '0'
				esc[3] = '0'
				esc[4] = jsonHexDigits[b>>4]
				esc[5] = jsonHexDigits[b&0xF]
				_, err = bw.Write(esc[:])
			}
			if err != nil {
				return err
			}
			i++
			start = i
			continue
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		if c == utf8.RuneError && size == 1 {
			if start < i {
				if _, err := bw.WriteString(s[start:i]); err != nil {
					return err
				}
			}
			if _, err := bw.WriteString(`\ufffd`); err != nil {
				return err
			}
			i += size
			start = i
			continue
		}
		if c == '\u2028' || c == '\u2029' {
			if start < i {
				if _, err := bw.WriteString(s[start:i]); err != nil {
					return err
				}
			}
			var esc [6]byte
			esc[0] = '\\'
			esc[1] = 'u'
			esc[2] = '2'
			esc[3] = '0'
			esc[4] = '2'
			esc[5] = jsonHexDigits[c&0xF]
			if _, err := bw.Write(esc[:]); err != nil {
				return err
			}
			i += size
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		if _, err := bw.WriteString(s[start:]); err != nil {
			return err
		}
	}
	return bw.WriteByte('"')
}

func writeJSONRow(bw *bufio.Writer, cols []jsonColumn, row []string, rowIndex int, hasRowIndex bool, objIndent, fieldIndent string, numBuf []byte) error {
	if len(cols) == 0 || (len(cols) == 1 && cols[0].isRowIndex && !hasRowIndex) {
		_, err := bw.WriteString("{}")
		return err
	}

	if _, err := bw.WriteString("{\n"); err != nil {
		return err
	}

	first := true
	for i := range cols {
		col := cols[i]
		if col.isRowIndex && !hasRowIndex {
			continue
		}
		if !first {
			if _, err := bw.WriteString(",\n"); err != nil {
				return err
			}
		}
		first = false

		if _, err := bw.WriteString(fieldIndent); err != nil {
			return err
		}
		if _, err := bw.WriteString(col.encodedKey); err != nil {
			return err
		}
		if col.isRowIndex {
			if _, err := bw.Write(strconv.AppendInt(numBuf[:0], int64(rowIndex), 10)); err != nil {
				return err
			}
		} else {
			val := ""
			if col.colIdx < len(row) {
				val = row[col.colIdx]
			}
			if err := writeJSONString(bw, val); err != nil {
				return err
			}
		}
	}

	if err := bw.WriteByte('\n'); err != nil {
		return err
	}
	if _, err := bw.WriteString(objIndent); err != nil {
		return err
	}
	return bw.WriteByte('}')
}

func writeJSONMetadataResponse(out io.Writer, cfg core.TableConfig, matched core.MatchedRows, offset int, includeRowIndex bool) error {
	bw := bufio.NewWriterSize(out, jsonStreamBufferSize)
	cols := buildJSONColumnPlan(cfg.Headers, includeRowIndex)
	var numBuf [24]byte

	if _, err := bw.WriteString("{\n  \"data\": "); err != nil {
		return err
	}
	if len(matched) == 0 {
		if _, err := bw.WriteString("[]"); err != nil {
			return err
		}
	} else {
		if _, err := bw.WriteString("[\n"); err != nil {
			return err
		}
		for i, mr := range matched {
			if i > 0 {
				if _, err := bw.WriteString(",\n"); err != nil {
					return err
				}
			}
			if _, err := bw.WriteString("    "); err != nil {
				return err
			}
			if err := writeJSONRow(bw, cols, mr.Row, mr.Index, includeRowIndex, "    ", "      ", numBuf[:0]); err != nil {
				return err
			}
		}
		if _, err := bw.WriteString("\n  ]"); err != nil {
			return err
		}
	}

	if _, err := bw.WriteString(",\n  \"meta\": {\n    \"etag\": "); err != nil {
		return err
	}
	if err := writeJSONString(bw, cfg.ETag); err != nil {
		return err
	}

	if _, err := bw.WriteString(",\n    \"indices_retrieved\": "); err != nil {
		return err
	}
	if len(matched) == 0 {
		if _, err := bw.WriteString("[]"); err != nil {
			return err
		}
	} else {
		if _, err := bw.WriteString("[\n"); err != nil {
			return err
		}
		for i, mr := range matched {
			if i > 0 {
				if _, err := bw.WriteString(",\n"); err != nil {
					return err
				}
			}
			if _, err := bw.WriteString("      "); err != nil {
				return err
			}
			if _, err := bw.Write(strconv.AppendInt(numBuf[:0], int64(mr.Index), 10)); err != nil {
				return err
			}
		}
		if _, err := bw.WriteString("\n    ]"); err != nil {
			return err
		}
	}

	if _, err := bw.WriteString(",\n    \"offset\": "); err != nil {
		return err
	}
	if _, err := bw.Write(strconv.AppendInt(numBuf[:0], int64(offset), 10)); err != nil {
		return err
	}
	if _, err := bw.WriteString(",\n    \"returned_rows\": "); err != nil {
		return err
	}
	if _, err := bw.Write(strconv.AppendInt(numBuf[:0], int64(len(matched)), 10)); err != nil {
		return err
	}
	if _, err := bw.WriteString(",\n    \"total_rows\": "); err != nil {
		return err
	}
	if _, err := bw.Write(strconv.AppendInt(numBuf[:0], int64(cfg.RowCount), 10)); err != nil {
		return err
	}

	if _, err := bw.WriteString("\n  },\n  \"schema\": {\n    \"columns\": "); err != nil {
		return err
	}
	if cfg.Headers == nil {
		if _, err := bw.WriteString("null"); err != nil {
			return err
		}
	} else if len(cfg.Headers) == 0 {
		if _, err := bw.WriteString("[]"); err != nil {
			return err
		}
	} else {
		if _, err := bw.WriteString("[\n"); err != nil {
			return err
		}
		for i, h := range cfg.Headers {
			if i > 0 {
				if _, err := bw.WriteString(",\n"); err != nil {
					return err
				}
			}
			if _, err := bw.WriteString("      "); err != nil {
				return err
			}
			if err := writeJSONString(bw, h); err != nil {
				return err
			}
		}
		if _, err := bw.WriteString("\n    ]"); err != nil {
			return err
		}
	}

	if _, err := bw.WriteString("\n  },\n  \"status\": \"success\"\n}\n"); err != nil {
		return err
	}
	return bw.Flush()
}

// JSONRenderer formats and writes the table as a JSON array of objects.
type JSONRenderer struct {
	IncludeRowIndex bool
	Matched         core.MatchedRows
}

func (j JSONRenderer) Render(out io.Writer, headers []string, rows [][]string) error {
	bw := bufio.NewWriterSize(out, jsonStreamBufferSize)
	if len(rows) == 0 {
		if _, err := bw.WriteString("[]\n"); err != nil {
			return err
		}
		return bw.Flush()
	}

	cols := buildJSONColumnPlan(headers, j.IncludeRowIndex)
	var numBuf [24]byte

	if _, err := bw.WriteString("[\n"); err != nil {
		return err
	}
	for i, row := range rows {
		if i > 0 {
			if _, err := bw.WriteString(",\n"); err != nil {
				return err
			}
		}
		if _, err := bw.WriteString("  "); err != nil {
			return err
		}
		hasRowIndex := j.IncludeRowIndex && i < len(j.Matched)
		rowIndex := 0
		if hasRowIndex {
			rowIndex = j.Matched[i].Index
		}
		if err := writeJSONRow(bw, cols, row, rowIndex, hasRowIndex, "  ", "    ", numBuf[:0]); err != nil {
			return err
		}
	}
	if _, err := bw.WriteString("\n]\n"); err != nil {
		return err
	}
	return bw.Flush()
}

// CSVRenderer formats and writes the table in CSV or TSV format.
type CSVRenderer struct {
	Comma rune
}

func (c CSVRenderer) Render(out io.Writer, headers []string, rows [][]string) error {
	w := csv.NewWriter(out)
	if c.Comma != 0 {
		w.Comma = c.Comma
	}
	if err := w.Write(headers); err != nil {
		return err
	}
	for _, row := range rows {
		writeRow := make([]string, len(headers))
		for i := range headers {
			if i < len(row) {
				writeRow[i] = row[i]
			}
		}
		if err := w.Write(writeRow); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

// isTerminal returns true if the writer is an interactive terminal.
func isTerminal(w io.Writer) bool {
	if f, ok := w.(*os.File); ok {
		return term.IsTerminal(int(f.Fd()))
	}
	return false
}

func getTerminalWidth() int {
	if term.IsTerminal(int(os.Stdout.Fd())) {
		w, _, err := term.GetSize(int(os.Stdout.Fd()))
		if err == nil && w > 20 {
			return w
		}
	}
	return 100
}

func splitWordByDisplayWidth(word string, width int) []string {
	var chunks []string
	var buf strings.Builder
	bufWidth := 0

	g := uniseg.NewGraphemes(word)
	for g.Next() {
		cluster := g.Str()
		cw := g.Width()
		if bufWidth > 0 && bufWidth+cw > width {
			chunks = append(chunks, buf.String())
			buf.Reset()
			bufWidth = 0
		}
		buf.WriteString(cluster)
		bufWidth += cw
		if bufWidth >= width {
			chunks = append(chunks, buf.String())
			buf.Reset()
			bufWidth = 0
		}
	}
	if buf.Len() > 0 {
		chunks = append(chunks, buf.String())
	}
	return chunks
}

// WrapSoft wraps text into lines of at most width display columns at whitespace boundaries.
func WrapSoft(text string, width int) []string {
	if width <= 0 {
		return []string{text}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{""}
	}

	paragraphs := strings.Split(text, "\n")
	var result []string

	for _, p := range paragraphs {
		p = strings.TrimSpace(p)
		if p == "" {
			result = append(result, "")
			continue
		}

		words := strings.Fields(p)
		var currentLine strings.Builder
		currentLen := 0

		for _, word := range words {
			wLen := displayWidth(word)
			if wLen > width {
				if currentLen > 0 {
					result = append(result, currentLine.String())
					currentLine.Reset()
					currentLen = 0
				}
				chunks := splitWordByDisplayWidth(word, width)
				for i, chunk := range chunks {
					if i < len(chunks)-1 {
						result = append(result, chunk)
					} else {
						currentLine.WriteString(chunk)
						currentLen = displayWidth(chunk)
					}
				}
			} else if currentLen == 0 {
				currentLine.WriteString(word)
				currentLen = wLen
			} else if currentLen+1+wLen <= width {
				currentLine.WriteString(" ")
				currentLine.WriteString(word)
				currentLen += 1 + wLen
			} else {
				result = append(result, currentLine.String())
				currentLine.Reset()
				currentLine.WriteString(word)
				currentLen = wLen
			}
		}
		if currentLine.Len() > 0 {
			result = append(result, currentLine.String())
		}
	}

	if len(result) == 0 {
		return []string{""}
	}
	return result
}

// VerticalCardRenderer formats and writes each record as an expanded vertical card.
type VerticalCardRenderer struct {
	MaxWidth int
}

func (v VerticalCardRenderer) Render(out io.Writer, headers []string, rows [][]string) error {
	w := v.MaxWidth
	if w <= 0 {
		w = getTerminalWidth()
	}
	if w < 40 {
		w = 40
	}

	maxHeaderLen := 0
	for _, h := range headers {
		hl := displayWidth(h)
		if hl > maxHeaderLen {
			maxHeaderLen = hl
		}
	}

	valWidth := w - maxHeaderLen - 4
	if valWidth < 20 {
		valWidth = 20
	}

	for rIdx, row := range rows {
		recordLabel := fmt.Sprintf("-[ RECORD %d ]", rIdx+1)
		dashes := w - displayWidth(recordLabel)
		if dashes < 2 {
			dashes = 2
		}
		if _, err := fmt.Fprintf(out, "%s%s\n", recordLabel, strings.Repeat("-", dashes)); err != nil {
			return err
		}

		for cIdx, h := range headers {
			val := ""
			if cIdx < len(row) {
				val = row[cIdx]
			}
			wrapped := WrapSoft(val, valWidth)
			paddedHeader := formatAlignedCell(h, maxHeaderLen, "right")
			for subIdx, subLine := range wrapped {
				if subIdx == 0 {
					if _, err := fmt.Fprintf(out, "%s : %s\n", paddedHeader, subLine); err != nil {
						return err
					}
				} else {
					if _, err := fmt.Fprintf(out, "%s   %s\n", strings.Repeat(" ", maxHeaderLen), subLine); err != nil {
						return err
					}
				}
			}
		}
		if _, err := fmt.Fprintln(out); err != nil {
			return err
		}
	}
	return nil
}

type ColumnPlacement struct {
	ColIdx int
	Width  int
}

type LinePlacement struct {
	StartIndex int
	Columns    []ColumnPlacement
}

func computeLinePlacements(headers []string, rows [][]string, W int) []LinePlacement {
	totalCols := len(headers)
	colMax := make([]int, totalCols)
	for i, h := range headers {
		colMax[i] = displayWidth(h)
	}
	for _, row := range rows {
		for i, val := range row {
			if i < totalCols {
				lines := strings.Split(strings.TrimSpace(val), "\n")
				for _, l := range lines {
					w := displayWidth(strings.TrimRight(l, "\r"))
					if w > colMax[i] {
						colMax[i] = w
					}
				}
			}
		}
	}

	totalNaturalWidth := 1
	for c := 0; c < totalCols; c++ {
		colW := colMax[c]
		minW := displayWidth(headers[c])
		if colW < minW {
			colW = minW
		}
		if colW < 1 {
			colW = 1
		}
		colMax[c] = colW
		totalNaturalWidth += colW + 3
	}

	// If the entire table fits naturally within W on a single line, do not stretch or fold.
	if totalNaturalWidth <= W {
		lp := LinePlacement{
			StartIndex: 0,
			Columns:    make([]ColumnPlacement, totalCols),
		}
		for c := 0; c < totalCols; c++ {
			lp.Columns[c] = ColumnPlacement{ColIdx: c, Width: colMax[c]}
		}
		return []LinePlacement{lp}
	}

	var lines []LinePlacement
	colIdx := 0

	for lineIdx := 0; colIdx < totalCols; lineIdx++ {
		startIdx := lineIdx
		maxStart := W / 2
		if maxStart < 1 {
			maxStart = 1
		}
		if startIdx > maxStart {
			startIdx = maxStart
		}

		availWidth := W - startIdx - 1
		if availWidth < 10 {
			availWidth = 10
		}
		halfLine := availWidth / 2

		lp := LinePlacement{
			StartIndex: startIdx,
		}

		currentX := startIdx + 1

		for colIdx < totalCols {
			c := colIdx
			isLong := colMax[c] > halfLine

			if isLong {
				if len(lp.Columns) == 0 {
					colW := W - currentX - 3
					if colW < halfLine {
						colW = halfLine
					}
					lp.Columns = append(lp.Columns, ColumnPlacement{ColIdx: c, Width: colW})
					currentX += colW + 3
					colIdx++
					break
				} else {
					rem := W - currentX - 3
					if rem >= halfLine {
						lp.Columns = append(lp.Columns, ColumnPlacement{ColIdx: c, Width: rem})
						currentX += rem + 3
						colIdx++
						break
					} else {
						break
					}
				}
			} else {
				colW := colMax[c]
				minW := displayWidth(headers[c])
				if colW < minW {
					colW = minW
				}
				if currentX+colW+3 <= W || len(lp.Columns) == 0 {
					if currentX+colW+3 > W {
						colW = W - currentX - 3
						if colW < 5 {
							colW = 5
						}
					}
					lp.Columns = append(lp.Columns, ColumnPlacement{ColIdx: c, Width: colW})
					currentX += colW + 3
					colIdx++
				} else {
					break
				}
			}
		}

		if len(lp.Columns) > 0 {
			used := startIdx + 1
			for _, cp := range lp.Columns {
				used += cp.Width + 3
			}
			rem := W - used
			if rem > 0 {
				lp.Columns[len(lp.Columns)-1].Width += rem
			}
			lines = append(lines, lp)
		}
	}

	return lines
}

// StaggeredTableRenderer formats table using single-tier staggered folding rules.
type StaggeredTableRenderer struct {
	Alignments []string
	MaxWidth   int
}

func (s StaggeredTableRenderer) Render(out io.Writer, headers []string, rows [][]string) error {
	if len(headers) == 0 {
		return nil
	}

	w := s.MaxWidth
	if w <= 0 {
		w = getTerminalWidth()
	}
	if w < 40 {
		w = 40
	}

	lines := computeLinePlacements(headers, rows, w)
	if len(lines) == 0 {
		return nil
	}

	var sb strings.Builder

	// Top border of Line 0
	sb.WriteString("┌")
	for i, cp := range lines[0].Columns {
		if i > 0 {
			sb.WriteString("┬")
		}
		sb.WriteString(strings.Repeat("─", cp.Width+2))
	}
	sb.WriteString("┐\n")

	// Header row for Line 0
	sb.WriteString("│")
	for _, cp := range lines[0].Columns {
		align := ""
		if cp.ColIdx < len(s.Alignments) {
			align = s.Alignments[cp.ColIdx]
		}
		sb.WriteString(" ")
		sb.WriteString(formatAlignedCell(headers[cp.ColIdx], cp.Width, align))
		sb.WriteString(" │")
	}
	sb.WriteString("\n")

	// Subsequent header lines (Line 1..k)
	for lIdx := 1; lIdx < len(lines); lIdx++ {
		lp := lines[lIdx]
		sb.WriteString(strings.Repeat("│", lp.StartIndex))
		sb.WriteString("┌")
		for i, cp := range lp.Columns {
			if i > 0 {
				sb.WriteString("┬")
			}
			sb.WriteString(strings.Repeat("─", cp.Width+2))
		}
		sb.WriteString("┤\n")

		sb.WriteString(strings.Repeat("│", lp.StartIndex))
		sb.WriteString("│")
		for _, cp := range lp.Columns {
			align := ""
			if cp.ColIdx < len(s.Alignments) {
				align = s.Alignments[cp.ColIdx]
			}
			sb.WriteString(" ")
			sb.WriteString(formatAlignedCell(headers[cp.ColIdx], cp.Width, align))
			sb.WriteString(" │")
		}
		sb.WriteString("\n")
	}

	// Separator between Header block and Data rows
	if len(lines) == 1 {
		sb.WriteString("├")
		for i, cp := range lines[0].Columns {
			if i > 0 {
				sb.WriteString("┼")
			}
			sb.WriteString(strings.Repeat("─", cp.Width+2))
		}
		sb.WriteString("┤\n")
	} else {
		lastLine := lines[len(lines)-1]
		sb.WriteString("╞")
		for r := 0; r < lastLine.StartIndex; r++ {
			sb.WriteString("╧")
		}
		usedSoFar := 1 + lastLine.StartIndex
		for i, cp := range lastLine.Columns {
			if i > 0 {
				sb.WriteString("╧")
				usedSoFar++
			}
			segLen := cp.Width + 2
			sb.WriteString(strings.Repeat("═", segLen))
			usedSoFar += segLen
		}
		if w > usedSoFar+1 {
			sb.WriteString(strings.Repeat("═", w-1-usedSoFar))
		}
		sb.WriteString("╡\n")
	}

	// Data rows
	for rIdx, row := range rows {
		for lIdx, lp := range lines {
			if lIdx > 0 {
				sb.WriteString(strings.Repeat("│", lp.StartIndex))
				sb.WriteString("┌")
				for i, cp := range lp.Columns {
					if i > 0 {
						sb.WriteString("┬")
					}
					sb.WriteString(strings.Repeat("─", cp.Width+2))
				}
				sb.WriteString("┤\n")
			}

			wrapped := make([][]string, len(lp.Columns))
			maxH := 1
			for cIdx, cp := range lp.Columns {
				val := ""
				if cp.ColIdx < len(row) {
					val = row[cp.ColIdx]
				}
				cellLines := WrapSoft(val, cp.Width)
				wrapped[cIdx] = cellLines
				if len(cellLines) > maxH {
					maxH = len(cellLines)
				}
			}

			for sub := 0; sub < maxH; sub++ {
				if lp.StartIndex > 0 {
					sb.WriteString(strings.Repeat("│", lp.StartIndex))
				}
				sb.WriteString("│")
				for cIdx, cp := range lp.Columns {
					lineText := ""
					if sub < len(wrapped[cIdx]) {
						lineText = wrapped[cIdx][sub]
					}
					align := ""
					if cp.ColIdx < len(s.Alignments) {
						align = s.Alignments[cp.ColIdx]
					}
					sb.WriteString(" ")
					sb.WriteString(formatAlignedCell(lineText, cp.Width, align))
					sb.WriteString(" │")
				}
				sb.WriteString("\n")
			}
		}

		if rIdx < len(rows)-1 {
			if len(lines) == 1 {
				sb.WriteString("├")
				for i, cp := range lines[0].Columns {
					if i > 0 {
						sb.WriteString("┼")
					}
					sb.WriteString(strings.Repeat("─", cp.Width+2))
				}
				sb.WriteString("┤\n")
			} else {
				lastLine := lines[len(lines)-1]
				sb.WriteString("├")
				for r := 0; r < lastLine.StartIndex; r++ {
					sb.WriteString("┴")
				}
				used := 1 + lastLine.StartIndex
				sb.WriteString(strings.Repeat("─", w-1-used))
				sb.WriteString("┤\n")
			}
		} else {
			if len(lines) == 1 {
				sb.WriteString("└")
				for i, cp := range lines[0].Columns {
					if i > 0 {
						sb.WriteString("┴")
					}
					sb.WriteString(strings.Repeat("─", cp.Width+2))
				}
				sb.WriteString("┘\n")
			} else {
				lastLine := lines[len(lines)-1]
				sb.WriteString("└")
				for r := 0; r < lastLine.StartIndex; r++ {
					sb.WriteString("┴")
				}
				used := 1 + lastLine.StartIndex
				sb.WriteString(strings.Repeat("─", w-1-used))
				sb.WriteString("┘\n")
			}
		}
	}

	_, err := io.WriteString(out, sb.String())
	return err
}

func NewListCmd() *cobra.Command {
	const whereFlagName = "where"
	var whereFlags []string
	var formatFlag string
	var nowrapFlag bool
	var expandedFlag bool
	var maxWidthFlag int
	var headFlag int
	var tailFlag int
	var indexFlag string
	var offsetFlag int
	var limitFlag int
	var includeRowNumberFlag bool
	var includeMetadataFlag bool

	cmd := &cobra.Command{
		Use:   "list <file>",
		Short: "List matching rows from table",
		Args:  wrapArgsWithHeadTailGuard(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			filePath := args[0]

			if expandedFlag {
				formatFlag = "expanded"
			}
			formatFlag = strings.ToLower(strings.TrimSpace(formatFlag))
			switch formatFlag {
			case "auto", "json", "csv", "tsv", "md", "markdown", "pretty", "expanded":
				// Valid format
			default:
				return fmt.Errorf("invalid format: %q (must be one of: auto, json, csv, tsv, md, markdown, pretty, expanded)", formatFlag)
			}

			var posOpts core.PositionalOptions
			if cmd.Flags().Changed("head") {
				posOpts.Head = &headFlag
			}
			if cmd.Flags().Changed("tail") {
				posOpts.Tail = &tailFlag
			}
			if cmd.Flags().Changed("index") {
				posOpts.Index = indexFlag
			}
			if cmd.Flags().Changed("offset") {
				posOpts.Offset = offsetFlag
			}
			if cmd.Flags().Changed("limit") {
				posOpts.Limit = &limitFlag
			}
			posOpts.IncludeRowNumber = includeRowNumberFlag

			filters, err := core.ParseFilters(whereFlags)
			if err != nil {
				return err
			}

			cfg, matched, err := core.ScanAndSelect(cmd.Context(), filePath, filters, posOpts)
			if err != nil {
				return err
			}
			headers := cfg.Headers
			if len(headers) == 0 {
				return fmt.Errorf("no gfm table headers found in %s", filePath)
			}

			if formatFlag == "json" {
				if includeMetadataFlag {
					return writeJSONMetadataResponse(cmd.OutOrStdout(), cfg, matched, posOpts.Offset, includeRowNumberFlag)
				}

				renderer := JSONRenderer{
					IncludeRowIndex: includeRowNumberFlag,
					Matched:         matched,
				}
				return renderer.Render(cmd.OutOrStdout(), headers, matched.Rows())
			}

			if includeMetadataFlag {
				switch formatFlag {
				case "csv":
					fmt.Fprintf(cmd.OutOrStdout(), "# etag: %s, total_rows: %d\n", cfg.ETag, cfg.RowCount)
				case "tsv":
					fmt.Fprintf(cmd.OutOrStdout(), "# etag: %s\ttotal_rows: %d\n", cfg.ETag, cfg.RowCount)
				default:
					fmt.Fprintf(cmd.OutOrStdout(), "ETag: %s | Rows: %d\n\n", cfg.ETag, cfg.RowCount)
				}
			}

			renderHeaders := headers
			renderAlignments := cfg.Alignments
			renderRows := matched.Rows()

			if includeRowNumberFlag {
				renderHeaders = append([]string{"#"}, headers...)
				if len(renderAlignments) > 0 {
					renderAlignments = append([]string{":---"}, renderAlignments...)
				}
				renderRows = make([][]string, len(matched))
				for i, mr := range matched {
					renderRows[i] = append([]string{strconv.Itoa(mr.Index)}, mr.Row...)
				}
			}

			var renderer TableRenderer
			switch formatFlag {
			case "csv":
				renderer = CSVRenderer{Comma: ','}
			case "tsv":
				renderer = CSVRenderer{Comma: '\t'}
			case "md", "markdown":
				renderer = GFMRenderer{Alignments: renderAlignments}
			case "expanded":
				renderer = VerticalCardRenderer{MaxWidth: maxWidthFlag}
			case "pretty":
				if nowrapFlag {
					renderer = PrettyRenderer{Alignments: renderAlignments}
				} else {
					renderer = StaggeredTableRenderer{Alignments: renderAlignments, MaxWidth: maxWidthFlag}
				}
			case "auto":
				if isTerminal(cmd.OutOrStdout()) {
					if nowrapFlag {
						renderer = PrettyRenderer{Alignments: renderAlignments}
					} else {
						renderer = StaggeredTableRenderer{Alignments: renderAlignments, MaxWidth: maxWidthFlag}
					}
				} else {
					renderer = GFMRenderer{Alignments: renderAlignments}
				}
			}

			return renderer.Render(cmd.OutOrStdout(), renderHeaders, renderRows)
		},
	}

	cmd.Flags().StringSliceVar(&whereFlags, whereFlagName, nil, "WHERE conditions (supported operators: =, ==, !=, like, regex)")
	cmd.Flags().StringVarP(&formatFlag, "format", "o", "auto", "Output format (auto, json, csv, tsv, md, pretty, expanded)")
	cmd.Flags().BoolVar(&nowrapFlag, "nowrap", false, "Disable folding and word-wrapping; force unconstrained single-line grid")
	cmd.Flags().BoolVarP(&expandedFlag, "expanded", "x", false, "Display records in expanded vertical key-value card view")
	cmd.Flags().IntVar(&maxWidthFlag, "max-width", 0, "Explicit maximum line width constraint (defaults to detected terminal width or 100)")
	cmd.Flags().IntVarP(&headFlag, "head", "H", 0, "Extract first N logical data rows from table start")
	cmd.Flags().IntVarP(&tailFlag, "tail", "T", 0, "Extract last N logical data rows from table end")
	cmd.Flags().StringVarP(&indexFlag, "index", "i", "", "Target 0-based logical row index, list (0,2,4), range (2..10, 2:10), or stepped slice (0..20..2)")
	cmd.Flags().IntVar(&offsetFlag, "offset", 0, "Zero-based row offset for pagination")
	cmd.Flags().IntVarP(&limitFlag, "limit", "l", 0, "Maximum number of rows to return")
	cmd.Flags().BoolVar(&includeRowNumberFlag, "include-row-number", false, "Inject 0-based row index (__row_index__ / #) into output")
	cmd.Flags().BoolVarP(&includeMetadataFlag, "include-metadata", "m", false, "Include ETag and summary metadata in output")

	cmd.Flags().Lookup("head").NoOptDefVal = "10"
	cmd.Flags().Lookup("tail").NoOptDefVal = "10"

	return cmd
}
