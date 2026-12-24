package core

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
)

// createAtomicTempFile creates a unique temporary file in the same directory as targetPath
// using os.CreateTemp (O_EXCL) so pre-existing symlinks are never followed.
// It preserves the permissions of targetPath if it exists as a regular file, or applies defaultPerm otherwise.
func createAtomicTempFile(targetPath string, defaultPerm os.FileMode) (*os.File, string, error) {
	perm := defaultPerm
	if info, err := os.Lstat(targetPath); err == nil && info.Mode().IsRegular() {
		perm = info.Mode().Perm()
	}

	tempFile, err := os.CreateTemp(filepath.Dir(targetPath), ".rowlite-*.tmp")
	if err != nil {
		return nil, "", err
	}
	tempPath := tempFile.Name()

	if err := tempFile.Chmod(perm); err != nil {
		_ = tempFile.Close()
		_ = os.Remove(tempPath)
		return nil, "", err
	}

	return tempFile, tempPath, nil
}

// AtomicWriteTable writes frontmatter config, headers, separator, and rows atomically using a temp file.
// It preserves unmodified surrounding content (non-table text and other frontmatter keys) if the table exists.
func AtomicWriteTable(ctx context.Context, filePath string, cfg TableConfig, rows [][]string) error {
	var beforeLines []string
	var afterLines []string
	hasExistingTable := false

	if _, err := os.Stat(filePath); err == nil {
		_, _, headerLineNum, scanErr := ScanTableHeaders(ctx, filePath)
		if scanErr == nil {
			// Partition the file into beforeLines and afterLines
			file, err := os.Open(filePath)
			if err == nil {
				scanner := bufio.NewScanner(file)
				lineNum := 0
				tableEnded := false

				for scanner.Scan() {
					lineNum++
					line := scanner.Text()

					if lineNum < headerLineNum {
						beforeLines = append(beforeLines, line)
						continue
					}

					if !tableEnded {
						if lineNum == headerLineNum || lineNum == headerLineNum+1 {
							// skip headers and separator
							continue
						}
						// For lines after separator, check if they are table rows
						trimmed := strings.TrimSpace(line)
						if isTableRow(trimmed) {
							// skip table rows
							continue
						}
						tableEnded = true
					}

					afterLines = append(afterLines, line)
				}
				file.Close() // Close file handle immediately to prevent sharing violation on Windows
				if err := scanner.Err(); err == nil {
					hasExistingTable = true
				}
			}
		}
	}

	tempFile, tempPath, err := createAtomicTempFile(filePath, 0644)
	if err != nil {
		return err
	}
	renamed := false
	defer func() {
		if tempFile != nil {
			_ = tempFile.Close()
		}
		if !renamed {
			_ = os.Remove(tempPath)
		}
	}()

	writer := bufio.NewWriter(tempFile)

	if hasExistingTable {
		// Write the original unmodified content before the table
		for _, line := range beforeLines {
			_, err = writer.WriteString(line)
			if err == nil {
				_, err = writer.WriteString("\n")
			}
			if err != nil {
				return err
			}
		}
	} else {
		// Write config frontmatter from scratch if no existing table/file
		frontmatterStr := SerializeConfig(cfg)
		if frontmatterStr != "" {
			_, err = writer.WriteString(frontmatterStr)
			if err != nil {
				return err
			}
		}
	}

	// Write table headers
	_, err = writer.WriteString(FormatGFMLine(cfg.Headers))
	if err == nil {
		_, err = writer.WriteString("\n")
	}
	if err != nil {
		return err
	}

	// Write table alignments
	_, err = writer.WriteString(FormatGFMLine(cfg.Alignments))
	if err == nil {
		_, err = writer.WriteString("\n")
	}
	if err != nil {
		return err
	}

	// Write table rows
	for _, row := range rows {
		_, err = writer.WriteString(FormatGFMLine(row))
		if err == nil {
			_, err = writer.WriteString("\n")
		}
		if err != nil {
			return err
		}
	}

	if hasExistingTable {
		// Write the original unmodified content after the table
		for _, line := range afterLines {
			_, err = writer.WriteString(line)
			if err == nil {
				_, err = writer.WriteString("\n")
			}
			if err != nil {
				return err
			}
		}
	}

	err = writer.Flush()
	if err != nil {
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	tempFile = nil

	if err := os.Rename(tempPath, filePath); err != nil {
		return err
	}
	renamed = true
	return nil
}
