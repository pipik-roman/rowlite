package core

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
)

// RowliteTable holds parsed GFM table cells and column metadata (full-memory model)
type RowliteTable struct {
	Headers    []string
	Rows       [][]string
	Alignments []string
}

// SplitGFMLine parses a GFM table row line, splitting columns by unescaped pipe symbols.
func SplitGFMLine(line string) ([]string, error) {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty line")
	}
	if trimmed[0] != '|' || trimmed[len(trimmed)-1] != '|' {
		return nil, fmt.Errorf("gfm table row must start and end with '|'")
	}

	var cells []string
	var currentCell bytes.Buffer

	for i := 1; i < len(trimmed)-1; i++ {
		c := trimmed[i]
		if c == '\\' {
			// Check if the next character is a pipe or a backslash
			if i+1 < len(trimmed)-1 && (trimmed[i+1] == '|' || trimmed[i+1] == '\\') {
				currentCell.WriteByte(trimmed[i+1])
				i++
				continue
			}
		}
		if c == '|' {
			cells = append(cells, strings.TrimSpace(currentCell.String()))
			currentCell.Reset()
		} else {
			currentCell.WriteByte(c)
		}
	}
	cells = append(cells, strings.TrimSpace(currentCell.String()))

	return cells, nil
}

// GFMWriter is the minimal writer interface required by WriteGFMLine.
// Both *bufio.Writer and *strings.Builder satisfy this interface.
type GFMWriter interface {
	io.StringWriter
	io.ByteWriter
}

// WriteGFMLine writes a list of cell strings formatted as a standard GFM pipe-separated line
// directly to w without allocating an intermediate string.
func WriteGFMLine(w GFMWriter, cells []string) error {
	if err := w.WriteByte('|'); err != nil {
		return err
	}
	for _, cell := range cells {
		if err := w.WriteByte(' '); err != nil {
			return err
		}
		start := 0
		for i := 0; i < len(cell); i++ {
			c := cell[i]
			if c == '|' || c == '\\' {
				if i > start {
					if _, err := w.WriteString(cell[start:i]); err != nil {
						return err
					}
				}
				if c == '|' {
					if _, err := w.WriteString(`\|`); err != nil {
						return err
					}
				} else {
					if _, err := w.WriteString(`\\`); err != nil {
						return err
					}
				}
				start = i + 1
			}
		}
		if start < len(cell) {
			if _, err := w.WriteString(cell[start:]); err != nil {
				return err
			}
		}
		if _, err := w.WriteString(" |"); err != nil {
			return err
		}
	}
	return nil
}

// FormatGFMLine formats a list of cell strings into a standard GFM pipe-separated line.
func FormatGFMLine(cells []string) string {
	n := 1 + len(cells)*3
	for _, cell := range cells {
		n += len(cell)
	}
	var sb strings.Builder
	sb.Grow(n)
	_ = WriteGFMLine(&sb, cells)
	return sb.String()
}

// ValidateSeparatorLine checks if a parsed set of GFM cells corresponds to a table header separator.
// Returns an error describing why validation failed if invalid, or nil if valid.
func ValidateSeparatorLine(cells []string) error {
	if len(cells) == 0 {
		return fmt.Errorf("separator row is empty")
	}
	for i, cell := range cells {
		trimmed := strings.TrimSpace(cell)
		if len(trimmed) == 0 {
			return fmt.Errorf("column %d is empty and missing hyphens ('-')", i+1)
		}
		hasDash := false
		for _, c := range trimmed {
			if c == '-' {
				hasDash = true
			} else if c != ':' {
				return fmt.Errorf("column %d contains invalid character %q (only hyphens '-' and alignment colons ':' are allowed)", i+1, string(c))
			}
		}
		if !hasDash {
			return fmt.Errorf("column %d is missing hyphens ('-')", i+1)
		}
	}
	return nil
}

// IsSeparatorLine checks if a parsed set of GFM cells corresponds to a table header separator.
func IsSeparatorLine(cells []string) bool {
	return ValidateSeparatorLine(cells) == nil
}

// ScanTableHeaders reads a file line-by-line and returns:
// - headers: list of header names
// - alignments: raw alignment cells
// - headerLineNum: 1-based line number of the header row (row 0 of table)
// - error: any parsing error or table-not-found error
func ScanTableHeaders(ctx context.Context, filePath string) (headers []string, alignments []string, headerLineNum int, err error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, nil, 0, err
	}
	defer file.Close()

	reader := bufio.NewReader(file)
	lineNum := 0
	var lastCells []string
	var lastLineNum int

	for {
		lineNum++
		lineBytes, isPrefix, readErr := reader.ReadLine()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, nil, 0, readErr
		}
		var lineBuf bytes.Buffer
		lineBuf.Write(lineBytes)
		for isPrefix {
			var moreBytes []byte
			moreBytes, isPrefix, readErr = reader.ReadLine()
			if readErr != nil && readErr != io.EOF {
				return nil, nil, 0, readErr
			}
			lineBuf.Write(moreBytes)
		}
		line := lineBuf.String()
		trimmed := strings.TrimSpace(line)

		if isTableRow(trimmed) {
			cells, parseErr := SplitGFMLine(line)
			if parseErr == nil {
				if lastCells != nil {
					sepErr := ValidateSeparatorLine(cells)
					if sepErr == nil {
						if len(cells) != len(lastCells) {
							return nil, nil, 0, fmt.Errorf("separator row column count (%d) at line %d mismatch with header row column count (%d) at line %d", len(cells), lineNum, len(lastCells), lastLineNum)
						}
						return lastCells, cells, lastLineNum, nil
					}
					return nil, nil, 0, fmt.Errorf("invalid separator row at line %d: %w", lineNum, sepErr)
				}
				lastCells = cells
				lastLineNum = lineNum
			} else {
				lastCells = nil
				lastLineNum = 0
			}
		} else {
			lastCells = nil
			lastLineNum = 0
		}
	}

	return nil, nil, 0, fmt.Errorf("no gfm table found in %s", filePath)
}

// isTableRow checks if a trimmed line meets the GFM table row criteria.
func isTableRow(trimmed string) bool {
	return len(trimmed) > 0 && trimmed[0] == '|' && strings.Count(trimmed, "|") >= 2
}
