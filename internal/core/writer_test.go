package core_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pipik-roman/rowlite/internal/core"
)

func TestStreamTransformTable_AppendAndTransform(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_test_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	content := `# Title
Some notes.

| id | name |
| --- | --- |
| 1 | Alice |

## Footer
Footer note.`
	if _, err := tmpFile.WriteString(content); err != nil {
		t.Fatalf("Failed to write to temp file: %v", err)
	}
	tmpFile.Close()

	cfg, _, err := core.ParseFrontmatterAndContent(context.Background(), tmpFile.Name(), core.ContentModeNone)
	if err != nil {
		t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
	}

	transformer := func(physicalRowIdx int, cells []string) ([]core.RowAction, error) {
		if cells != nil {
			return []core.RowAction{{Type: core.ActionKeep}}, nil
		}
		// Boundary event: append new row
		return []core.RowAction{
			{
				Type:  core.ActionInsert,
				Cells: []string{"2", "Bob"},
			},
		}, nil
	}

	_, err = core.StreamTransformTable(context.Background(), tmpFile.Name(), cfg, transformer)
	if err != nil {
		t.Fatalf("StreamTransformTable() error = %v", err)
	}

	bytes, err := os.ReadFile(tmpFile.Name())
	if err != nil {
		t.Fatalf("Failed to read file: %v", err)
	}
	wantContent := `# Title
Some notes.

| id | name |
| --- | --- |
| 1 | Alice |
| 2 | Bob |

## Footer
Footer note.
`
	if string(bytes) != wantContent {
		t.Errorf("content got = %q, want %q", string(bytes), wantContent)
	}
}

func TestAtomicWriteTable(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "rowlite_test_*.md")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer os.Remove(tmpFile.Name())
	tmpFile.Close()

	headers := []string{"id", "name"}
	alignments := []string{"---", "---"}
	rows := [][]string{
		{"1", "Alice"},
		{"2", "Bob"},
	}

	err = core.AtomicWriteTable(context.Background(), tmpFile.Name(), core.TableConfig{Headers: headers, Alignments: alignments}, rows)
	if err != nil {
		t.Fatalf("AtomicWriteTable() error = %v", err)
	}

	bytes, err := os.ReadFile(tmpFile.Name())
	if err != nil {
		t.Fatalf("Failed to read file: %v", err)
	}
	wantContent := `| id | name |
| --- | --- |
| 1 | Alice |
| 2 | Bob |
`
	if string(bytes) != wantContent {
		t.Errorf("content got = %q, want %q", string(bytes), wantContent)
	}
}

func TestSafeAtomicWrites_SymlinkAndPermissions(t *testing.T) {
	initialTable := "| id | name |\n| --- | --- |\n| 1 | Alice |\n"

	t.Run("StreamTransformTable ignores tmp symlink and preserves 0600", func(t *testing.T) {
		workDir := t.TempDir()
		outsideDir := t.TempDir()

		tablePath := filepath.Join(workDir, "table.md")
		if err := os.WriteFile(tablePath, []byte(initialTable), 0600); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(tablePath, 0600); err != nil {
				t.Fatalf("Chmod failed: %v", err)
			}
		}

		canaryPath := filepath.Join(outsideDir, "canary.txt")
		const canaryContent = "ORIGINAL_CANARY_STREAM"
		if err := os.WriteFile(canaryPath, []byte(canaryContent), 0644); err != nil {
			t.Fatalf("WriteFile canary failed: %v", err)
		}

		symlinkPath := tablePath + ".tmp"
		symlinkCreated := true
		if err := os.Symlink(canaryPath, symlinkPath); err != nil {
			if runtime.GOOS == "windows" {
				symlinkCreated = false
			} else {
				t.Fatalf("Symlink failed: %v", err)
			}
		}

		cfg, _, err := core.ParseFrontmatterAndContent(context.Background(), tablePath, core.ContentModeNone)
		if err != nil {
			t.Fatalf("ParseFrontmatterAndContent failed: %v", err)
		}

		transformer := func(physicalRowIdx int, cells []string) ([]core.RowAction, error) {
			if cells != nil {
				return []core.RowAction{{Type: core.ActionKeep}}, nil
			}
			return []core.RowAction{{Type: core.ActionInsert, Cells: []string{"2", "Bob"}}}, nil
		}

		if _, err := core.StreamTransformTable(context.Background(), tablePath, cfg, transformer); err != nil {
			t.Fatalf("StreamTransformTable failed: %v", err)
		}

		if symlinkCreated {
			gotCanary, err := os.ReadFile(canaryPath)
			if err != nil {
				t.Fatalf("ReadFile canary failed: %v", err)
			}
			if string(gotCanary) != canaryContent {
				t.Fatalf("canary file was modified via .tmp symlink: got %q, want %q", string(gotCanary), canaryContent)
			}
		}

		if runtime.GOOS != "windows" {
			info, err := os.Stat(tablePath)
			if err != nil {
				t.Fatalf("Stat failed: %v", err)
			}
			if gotPerm := info.Mode().Perm(); gotPerm != 0600 {
				t.Errorf("table permissions = %#o, want 0600", gotPerm)
			}
		}
	})

	t.Run("AtomicWriteTable ignores tmp symlink and preserves 0600", func(t *testing.T) {
		workDir := t.TempDir()
		outsideDir := t.TempDir()

		tablePath := filepath.Join(workDir, "table.md")
		if err := os.WriteFile(tablePath, []byte(initialTable), 0600); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(tablePath, 0600); err != nil {
				t.Fatalf("Chmod failed: %v", err)
			}
		}

		canaryPath := filepath.Join(outsideDir, "canary.txt")
		const canaryContent = "ORIGINAL_CANARY_ATOMIC"
		if err := os.WriteFile(canaryPath, []byte(canaryContent), 0644); err != nil {
			t.Fatalf("WriteFile canary failed: %v", err)
		}

		symlinkPath := tablePath + ".tmp"
		symlinkCreated := true
		if err := os.Symlink(canaryPath, symlinkPath); err != nil {
			if runtime.GOOS == "windows" {
				symlinkCreated = false
			} else {
				t.Fatalf("Symlink failed: %v", err)
			}
		}

		cfg := core.TableConfig{
			Headers:    []string{"id", "name"},
			Alignments: []string{"---", "---"},
		}
		rows := [][]string{{"1", "Alice"}, {"2", "Bob"}}

		if err := core.AtomicWriteTable(context.Background(), tablePath, cfg, rows); err != nil {
			t.Fatalf("AtomicWriteTable failed: %v", err)
		}

		if symlinkCreated {
			gotCanary, err := os.ReadFile(canaryPath)
			if err != nil {
				t.Fatalf("ReadFile canary failed: %v", err)
			}
			if string(gotCanary) != canaryContent {
				t.Fatalf("canary file was modified via .tmp symlink: got %q, want %q", string(gotCanary), canaryContent)
			}
		}

		if runtime.GOOS != "windows" {
			info, err := os.Stat(tablePath)
			if err != nil {
				t.Fatalf("Stat failed: %v", err)
			}
			if gotPerm := info.Mode().Perm(); gotPerm != 0600 {
				t.Errorf("table permissions = %#o, want 0600", gotPerm)
			}
		}
	})

	t.Run("InitTable ignores tmp symlink and preserves 0600", func(t *testing.T) {
		workDir := t.TempDir()
		outsideDir := t.TempDir()

		tablePath := filepath.Join(workDir, "table.md")
		if err := os.WriteFile(tablePath, []byte(initialTable), 0600); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(tablePath, 0600); err != nil {
				t.Fatalf("Chmod failed: %v", err)
			}
		}

		canaryPath := filepath.Join(outsideDir, "canary.txt")
		const canaryContent = "ORIGINAL_CANARY_INIT"
		if err := os.WriteFile(canaryPath, []byte(canaryContent), 0644); err != nil {
			t.Fatalf("WriteFile canary failed: %v", err)
		}

		symlinkPath := tablePath + ".tmp"
		symlinkCreated := true
		if err := os.Symlink(canaryPath, symlinkPath); err != nil {
			if runtime.GOOS == "windows" {
				symlinkCreated = false
			} else {
				t.Fatalf("Symlink failed: %v", err)
			}
		}

		if err := core.InitTable(context.Background(), tablePath, []string{"id", "name"}, core.TableConfig{}); err != nil {
			t.Fatalf("InitTable failed: %v", err)
		}

		if symlinkCreated {
			gotCanary, err := os.ReadFile(canaryPath)
			if err != nil {
				t.Fatalf("ReadFile canary failed: %v", err)
			}
			if string(gotCanary) != canaryContent {
				t.Fatalf("canary file was modified via .tmp symlink: got %q, want %q", string(gotCanary), canaryContent)
			}
		}

		if runtime.GOOS != "windows" {
			info, err := os.Stat(tablePath)
			if err != nil {
				t.Fatalf("Stat failed: %v", err)
			}
			if gotPerm := info.Mode().Perm(); gotPerm != 0600 {
				t.Errorf("table permissions = %#o, want 0600", gotPerm)
			}
		}
	})

	t.Run("InitTable new file uses 0644 default permissions", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX permission mode check not applicable on Windows")
		}
		workDir := t.TempDir()
		tablePath := filepath.Join(workDir, "new_table.md")

		if err := core.InitTable(context.Background(), tablePath, []string{"id", "name"}, core.TableConfig{}); err != nil {
			t.Fatalf("InitTable failed: %v", err)
		}

		info, err := os.Stat(tablePath)
		if err != nil {
			t.Fatalf("Stat failed: %v", err)
		}
		if gotPerm := info.Mode().Perm(); gotPerm != 0644 {
			t.Errorf("new table permissions = %#o, want 0644", gotPerm)
		}
	})
}
